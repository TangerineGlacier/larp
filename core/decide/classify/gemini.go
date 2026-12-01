package classify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// GeminiAPI is the ClassifyResult.API of Gemini.
const GeminiAPI = "gemini-decisions"

// Gemini defaults.
const (
	// DefaultGeminiURL is the API root of the Gemini Decisions API.
	DefaultGeminiURL = "https://generativelanguage.googleapis.com/v1beta"
	// DefaultGeminiModel is the Gemini decision model.
	DefaultGeminiModel = "gemini-decision-1"
)

const geminiLabel = "Gemini Decisions API"

// Gemini API limits that larp checks before sending, so that a request it would refuse fails
// here with a clear message rather than as an HTTP 400.
const (
	geminiMaxQuestions = 1000
	geminiMaxOptions   = 255
	geminiMaxOptionLen = 128
)

// geminiQuestionID is the form a question key must have.
var geminiQuestionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// geminiImageTypes are the image media types the API takes inline.
var geminiImageTypes = []string{
	"image/png", "image/jpeg", "image/webp", "image/heic", "image/heif", "image/gif", "image/bmp", "image/tiff",
}

// geminiSafetyCodes are the error codes of a request blocked by Google's safety filters.
var geminiSafetyCodes = []string{"safety", "prohibited_content", "blocklist", "image_safety", "content_blocked"}

// Gemini is a contract.Classifier for Google's Gemini Decisions API (POST <url>/decisions,
// model gemini-decision-1). The questions and answers are System One's (noul, choice, score),
// in a different envelope: the state goes as one text block of JSON, images as blocks after
// it, the key in the x-goog-api-key header, and usage as total input tokens (output is never
// billed). Answers are calibrated probabilities; a yes/no probability stays in [0.01, 0.99].
//
// The zero values of the optional fields are usable. A Gemini is safe for concurrent use as
// long as its fields are not changed after the first call.
type Gemini struct {
	// BaseURL is the API root; empty means DefaultGeminiURL. The request goes to
	// BaseURL + "/decisions".
	BaseURL string
	// APIKey is sent in the x-goog-api-key header.
	APIKey string
	// Model is the model ID; empty means DefaultGeminiModel.
	Model string
	// Provider names the backend in results; the default is "google".
	Provider string
	// Pricing prices the input tokens the server reports; nil leaves the cost at zero.
	Pricing *contract.ModelPricing
	// Headers are sent with every request, after the defaults.
	Headers map[string]string
	// Timeout bounds one call; zero means only the context bounds it.
	Timeout time.Duration
	// HTTPClient sends the request; nil means a client with no timeout of its own.
	HTTPClient *http.Client
	// MaxQuestions is the most questions one request carries (at most geminiMaxQuestions); more
	// are sent in parts. Zero means geminiMaxQuestions. A request refused as too large is sent
	// again in halves.
	MaxQuestions int

	split splitState // the request size the server took after refusing a larger one
}

var _ contract.Classifier = (*Gemini)(nil)

// Classify implements contract.Classifier.
func (g *Gemini) Classify(ctx context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	if err := req.Validate(); err != nil {
		return nil, &contract.ProviderError{Message: err.Error(), Code: contract.ErrInvalidRequest}
	}
	limit := geminiMaxQuestions
	if g.MaxQuestions > 0 && g.MaxQuestions < limit {
		limit = g.MaxQuestions
	}
	return classifySplit(ctx, req, limit, &g.split, g.classifyRenamed)
}

// classifyRenamed sends req with question IDs the API accepts. The API takes only IDs of 1 to
// 64 of A-Z a-z 0-9 _ -, and the hooks name theirs after what they ask about ("tool:mcp__fs__
// read_file", "skill:<name>"), so when any ID does not fit, every question is sent as q0, q1, …
// in sorted order and the answers are mapped back.
func (g *Gemini) classifyRenamed(ctx context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	ids := slices.Sorted(maps.Keys(req.Questions))
	if !slices.ContainsFunc(ids, func(id string) bool { return !geminiQuestionID.MatchString(id) }) {
		return g.classifyOnce(ctx, req)
	}
	wire := &contract.ClassifyRequest{State: req.State, Images: req.Images, Questions: make(contract.Questions, len(ids))}
	original := make(map[string]string, len(ids))
	for i, id := range ids {
		w := "q" + strconv.Itoa(i)
		wire.Questions[w] = req.Questions[id]
		original[w] = id
	}
	res, err := g.classifyOnce(ctx, wire)
	if err != nil {
		return nil, err
	}
	answers := make(contract.Answers, len(res.Answers))
	for w, a := range res.Answers {
		answers[original[w]] = a
	}
	out := *res
	out.Answers = answers
	return &out, nil
}

// classifyOnce sends req as one request.
func (g *Gemini) classifyOnce(ctx context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	start := time.Now()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", geminiLabel, err)
	}
	if err := req.Validate(); err != nil {
		return nil, &contract.ProviderError{Message: err.Error(), Code: contract.ErrInvalidRequest}
	}
	endpoint, err := g.endpoint()
	if err != nil {
		return nil, err
	}
	if g.APIKey == "" {
		return nil, &contract.ProviderError{Message: "no API key for " + g.provider(), Code: contract.ErrAuth}
	}
	body, err := g.buildRequest(req)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("x-goog-api-key", g.APIKey)
	for k, v := range g.Headers {
		header.Set(k, v)
	}

	if g.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, g.Timeout)
		defer cancel()
	}
	h := hosted{label: geminiLabel, client: g.HTTPClient, timeout: g.Timeout, httpError: geminiHTTPError}
	data, err := h.post(ctx, endpoint, body, header)
	if err != nil {
		return nil, err
	}
	var reply wireReply
	if err := json.Unmarshal(data, &reply); err != nil {
		return nil, badReply(geminiLabel, "%v", err)
	}
	if reply.Answers == nil {
		return nil, badReply(geminiLabel, "no answers")
	}
	answers, err := parseAnswers(geminiLabel, req, reply.Answers)
	if err != nil {
		return nil, err
	}
	if err := req.CheckAnswers(answers); err != nil {
		return nil, badReply(geminiLabel, "%v", err)
	}
	return &contract.ClassifyResult{
		API: GeminiAPI, Provider: g.provider(), Model: g.model(), Answers: answers,
		Usage: g.usage(reply.Usage), StopReason: contract.ClassifierStop, Timestamp: start.UnixMilli(),
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}

func (g *Gemini) provider() string {
	if g.Provider != "" {
		return g.Provider
	}
	return "google"
}

func (g *Gemini) model() string {
	if g.Model != "" {
		return g.Model
	}
	return DefaultGeminiModel
}

func (g *Gemini) endpoint() (string, error) {
	base := g.BaseURL
	if base == "" {
		base = DefaultGeminiURL
	}
	u, err := url.Parse(strings.TrimRight(base, "/") + "/decisions")
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", &contract.ProviderError{Message: fmt.Sprintf("invalid Gemini URL %q", base), Code: contract.ErrInvalidRequest}
	}
	return u.String(), nil
}

// geminiBlock is one block of the request's input: the state as text, or an inline image.
type geminiBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
}

// geminiBoolCriteria is a noul question's criteria on the Gemini wire.
type geminiBoolCriteria struct {
	True  string `json:"true_description"`
	False string `json:"false_description"`
}

type geminiQuestion struct {
	Type         string `json:"type"`
	Instructions string `json:"instructions"`
	Criteria     any    `json:"criteria"`
}

type geminiRequest struct {
	Model     string                    `json:"model"`
	Input     []geminiBlock             `json:"input"`
	Questions map[string]geminiQuestion `json:"questions"`
}

func (g *Gemini) buildRequest(req *contract.ClassifyRequest) ([]byte, error) {
	bad := func(format string, args ...any) error {
		return &contract.ProviderError{Message: geminiLabel + ": " + fmt.Sprintf(format, args...), Code: contract.ErrInvalidRequest}
	}
	if len(req.Questions) > geminiMaxQuestions {
		return nil, bad("at most %d questions per request, got %d", geminiMaxQuestions, len(req.Questions))
	}
	// The docs ask for the state as serialized JSON in a text block, not as an object.
	var state bytes.Buffer
	if err := json.Compact(&state, req.State); err != nil {
		return nil, bad("state: %v", err)
	}
	w := geminiRequest{
		Model:     g.model(),
		Input:     []geminiBlock{{Type: "text", Text: state.String()}},
		Questions: make(map[string]geminiQuestion, len(req.Questions)),
	}
	for id, q := range req.Questions {
		if !geminiQuestionID.MatchString(id) {
			return nil, bad("question ID %q must be 1 to 64 of A-Z a-z 0-9 _ -", id)
		}
		switch q := q.(type) {
		case *contract.ChoiceQuestion:
			if len(q.Criteria) > geminiMaxOptions {
				return nil, bad("question %s: at most %d options, got %d", id, geminiMaxOptions, len(q.Criteria))
			}
			for opt := range q.Criteria {
				if len([]rune(opt)) > geminiMaxOptionLen || strings.TrimSpace(opt) != opt {
					return nil, bad("question %s: option %q must be at most %d characters with no leading or trailing space", id, opt, geminiMaxOptionLen)
				}
			}
			w.Questions[id] = geminiQuestion{"choice", q.Instructions, q.Criteria}
		case *contract.ScoreQuestion:
			if len(q.Criteria) > geminiMaxOptions {
				return nil, bad("question %s: at most %d levels, got %d", id, geminiMaxOptions, len(q.Criteria))
			}
			w.Questions[id] = geminiQuestion{"score", q.Instructions, q.Criteria}
		case *contract.BoolQuestion:
			w.Questions[id] = geminiQuestion{"noul", q.Instructions, geminiBoolCriteria{q.Criteria.True, q.Criteria.False}}
		}
	}
	for _, img := range req.Images {
		if !slices.Contains(geminiImageTypes, img.MimeType) {
			return nil, bad("unsupported image type %s for %s", img.MimeType, g.model())
		}
		w.Input = append(w.Input, geminiBlock{Type: "image", Data: img.Data, MimeType: img.MimeType})
	}
	data, err := json.Marshal(w)
	if err != nil {
		return nil, bad("encode request: %v", err)
	}
	return data, nil
}

// geminiHTTPError classifies a failed reply as httpError does, and names the safety code of a
// request Google's filters blocked: the same request will be blocked again, so it is not
// retryable, and the code tells the user why.
func geminiHTTPError(status int, body []byte) *contract.ProviderError {
	pe := httpError(geminiLabel, status, body)
	var v struct {
		Error struct {
			Code json.RawMessage `json:"code"`
		} `json:"error"`
	}
	var code string
	if json.Unmarshal(body, &v) == nil && json.Unmarshal(v.Error.Code, &code) == nil && slices.Contains(geminiSafetyCodes, code) {
		pe.Message = fmt.Sprintf("%s blocked the request (%s): %s", geminiLabel, code, errorDetail(body))
		pe.Code, pe.Retryable = contract.ErrInvalidRequest, false
	}
	return pe
}

// usage prices the reply's total_input_tokens, or returns nil when the reply has none.
func (g *Gemini) usage(raw json.RawMessage) *contract.Usage {
	if len(raw) == 0 {
		return nil
	}
	var u struct {
		Input *float64 `json:"total_input_tokens"`
	}
	if json.Unmarshal(raw, &u) != nil || u.Input == nil {
		return nil
	}
	in := int64(0)
	if !math.IsNaN(*u.Input) && *u.Input > 0 {
		in = int64(*u.Input)
	}
	usage := &contract.Usage{InputTokens: in}
	usage.TotalTokens = usage.SumTokens()
	if g.Pricing != nil {
		c := g.Pricing.Cost(*usage)
		usage.Cost = &c
	}
	return usage
}
