package classify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// SystemOneAPI is the ClassifyResult.API of SystemOne, as in pi.
const SystemOneAPI = "typesafe-system-one"

// ImageInput says how a server takes images (pi's SystemOneCompat.imageInput).
type ImageInput string

// Image input forms.
const (
	// ImagesAsAssets is TypeSafe's "assets" map, with the asset names placed before the state.
	// PNG and JPEG only, and the experimental-images opt-in header is sent.
	ImagesAsAssets ImageInput = "assets"
	// ImagesAsList is Clef's "images" list of data URLs. PNG, JPEG and WebP, at most four.
	ImagesAsList ImageInput = "images"
	// ImagesInState is OpenRouter's form: image_url parts placed before the state.
	ImagesInState ImageInput = "state-image-urls"
)

// maxListImages is how many images the "images" form takes.
const maxListImages = 4

// maxReply bounds how much of a reply is read.
const maxReply = 8 << 20

// imageOptInHeader is TypeSafe's opt-in for its experimental image input.
const imageOptInHeader = "TypeSafe-Danger-Zone-Images"

// SystemOne is a contract.Classifier for servers that speak the TypeSafe /v1/systemone
// protocol (TypeSafe's Jev, OpenRouter's relay of it, and compatible servers). The request
// and the reply are pi's (pi/packages/ai/src/api/system-one-shared.ts), with larp's bool
// questions mapped to the wire's "noul" type and back.
//
// The zero values of the optional fields are usable. A SystemOne is safe for concurrent use
// as long as its fields are not changed after the first call.
type SystemOne struct {
	// BaseURL is the API root, for example "https://api.typesafe.ai/v1/". The request goes to
	// BaseURL + "systemone".
	BaseURL string
	// APIKey is sent as a bearer token.
	APIKey string
	// Model is the model ID sent in the request.
	Model string
	// Provider names the backend in results; the default is "typesafe".
	Provider string
	// SupportsImages says that the model takes images. A request with images fails without it.
	SupportsImages bool
	// ImageInput is how images are sent. The default is ImagesInState for OpenRouter (by
	// provider name or host) and ImagesAsAssets otherwise.
	ImageInput ImageInput
	// Pricing prices the usage the server reports; nil leaves the cost at zero.
	Pricing *contract.ModelPricing
	// Headers are sent with every request, after the defaults.
	Headers map[string]string
	// Timeout bounds one call; zero means only the context bounds it. Policy gives a timeout
	// per hook through WithTimeout; this one is for a backend used on its own.
	Timeout time.Duration
	// HTTPClient sends the request; nil means a client with no timeout of its own.
	HTTPClient *http.Client
}

var _ contract.Classifier = (*SystemOne)(nil)

const systemOneLabel = "System One API"

// Classify implements contract.Classifier.
func (s *SystemOne) Classify(ctx context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	start := time.Now()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", systemOneLabel, err)
	}
	if err := req.Validate(); err != nil {
		return nil, &contract.ProviderError{Message: err.Error(), Code: contract.ErrInvalidRequest}
	}
	endpoint, err := s.endpoint()
	if err != nil {
		return nil, err
	}
	if s.APIKey == "" {
		return nil, &contract.ProviderError{
			Message: "no API key for " + s.provider(), Code: contract.ErrAuth,
		}
	}
	body, extra, err := s.buildRequest(req)
	if err != nil {
		return nil, err
	}

	if s.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Timeout)
		defer cancel()
	}
	reply, err := s.post(ctx, endpoint, body, extra)
	if err != nil {
		return nil, err
	}
	answers, err := parseAnswers(req, reply.Answers)
	if err != nil {
		return nil, err
	}
	if err := req.CheckAnswers(answers); err != nil {
		return nil, badReply(systemOneLabel, "%v", err)
	}
	res := &contract.ClassifyResult{
		API: SystemOneAPI, Provider: s.provider(), Model: s.Model, Answers: answers,
		StopReason: contract.ClassifierStop, Timestamp: start.UnixMilli(),
		DurationMs: time.Since(start).Milliseconds(),
	}
	res.Usage = s.usage(reply.Usage)
	return res, nil
}

func (s *SystemOne) provider() string {
	if s.Provider != "" {
		return s.Provider
	}
	return "typesafe"
}

func (s *SystemOne) endpoint() (string, error) {
	if s.BaseURL == "" || s.Model == "" {
		return "", &contract.ProviderError{Message: "system one backend needs a URL and a model", Code: contract.ErrInvalidRequest}
	}
	u, err := url.Parse(strings.TrimRight(s.BaseURL, "/") + "/systemone")
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", &contract.ProviderError{Message: fmt.Sprintf("invalid system one URL %q", s.BaseURL), Code: contract.ErrInvalidRequest}
	}
	return u.String(), nil
}

// isOpenRouter detects OpenRouter by provider name, which survives URL overrides, or by host.
func (s *SystemOne) isOpenRouter() bool {
	return s.Provider == "openrouter" || strings.Contains(s.BaseURL, "openrouter.ai")
}

// wireQuestion is a question as the System One wire takes it: bool is "noul".
type wireQuestion struct {
	Type         string `json:"type"`
	Instructions string `json:"instructions"`
	Criteria     any    `json:"criteria"`
}

type wireImageAsset struct {
	Type       string `json:"type"`
	Format     string `json:"format"`
	DataBase64 string `json:"data_base64"`
}

type wireImageURLPart struct {
	Type     string `json:"type"`
	ImageURL struct {
		URL string `json:"url"`
	} `json:"image_url"`
}

type wireRequest struct {
	Model     string                    `json:"model"`
	State     any                       `json:"state"`
	Questions map[string]wireQuestion   `json:"questions"`
	Assets    map[string]wireImageAsset `json:"assets,omitempty"`
	Images    []string                  `json:"images,omitempty"`
}

func (s *SystemOne) buildRequest(req *contract.ClassifyRequest) ([]byte, http.Header, error) {
	w := wireRequest{Model: s.Model, State: req.State, Questions: make(map[string]wireQuestion, len(req.Questions))}
	for id, q := range req.Questions {
		switch q := q.(type) {
		case *contract.ChoiceQuestion:
			w.Questions[id] = wireQuestion{"choice", q.Instructions, q.Criteria}
		case *contract.ScoreQuestion:
			w.Questions[id] = wireQuestion{"score", q.Instructions, q.Criteria}
		case *contract.BoolQuestion:
			w.Questions[id] = wireQuestion{"noul", q.Instructions, q.Criteria}
		}
	}
	extra := http.Header{}
	if len(req.Images) > 0 {
		if !s.SupportsImages {
			return nil, nil, &contract.ProviderError{
				Message: fmt.Sprintf("%s does not support image input for %s", systemOneLabel, s.Model), Code: contract.ErrInvalidRequest,
			}
		}
		mode := s.ImageInput
		if mode == "" {
			mode = ImagesAsAssets
			if s.isOpenRouter() {
				mode = ImagesInState
			}
		}
		if err := s.addImages(&w, mode, req.Images); err != nil {
			return nil, nil, err
		}
		if mode == ImagesAsAssets && !s.isOpenRouter() {
			extra.Set(imageOptInHeader, "true")
		}
	}
	data, err := json.Marshal(w)
	if err != nil {
		return nil, nil, &contract.ProviderError{Message: "encode request: " + err.Error(), Code: contract.ErrInvalidRequest}
	}
	return data, extra, nil
}

func (s *SystemOne) addImages(w *wireRequest, mode ImageInput, images []*contract.ImageBlock) error {
	bad := func(format string, args ...any) error {
		return &contract.ProviderError{Message: fmt.Sprintf(format, args...), Code: contract.ErrInvalidRequest}
	}
	state := w.State
	switch mode {
	case ImagesAsList:
		if len(images) > maxListImages {
			return bad("%s accepts at most %d images for %s, got %d", systemOneLabel, maxListImages, s.Model, len(images))
		}
		for _, img := range images {
			switch img.MimeType {
			case "image/png", "image/jpeg", "image/webp":
			default:
				return bad("%s accepts PNG, JPEG, and WebP images for %s, got %s", systemOneLabel, s.Model, img.MimeType)
			}
			w.Images = append(w.Images, "data:"+img.MimeType+";base64,"+img.Data)
		}
	case ImagesInState:
		parts := make([]any, 0, len(images)+1)
		for _, img := range images {
			var p wireImageURLPart
			p.Type = "image_url"
			p.ImageURL.URL = "data:" + img.MimeType + ";base64," + img.Data
			parts = append(parts, p)
		}
		parts = append(parts, state)
		w.State = parts
	case ImagesAsAssets:
		w.Assets = make(map[string]wireImageAsset, len(images))
		names := make([]any, 0, len(images)+1)
		for i, img := range images {
			var format string
			switch img.MimeType {
			case "image/png":
				format = "png"
			case "image/jpeg":
				format = "jpeg"
			default:
				return bad("%s accepts PNG and JPEG images for %s, got %s", systemOneLabel, s.Model, img.MimeType)
			}
			name := fmt.Sprintf("<image-%d>", i+1)
			w.Assets[name] = wireImageAsset{"image", format, img.Data}
			names = append(names, name)
		}
		// Every asset must be referenced; the names go before the state.
		names = append(names, state)
		w.State = names
	default:
		return bad("unknown image input form %q", mode)
	}
	return nil
}

type wireReply struct {
	Answers map[string]json.RawMessage `json:"answers"`
	Usage   json.RawMessage            `json:"usage"`
}

// post sends the request and decodes the reply, classifying every failure.
func (s *SystemOne) post(ctx context.Context, endpoint string, body []byte, extra http.Header) (*wireReply, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, &contract.ProviderError{Message: err.Error(), Code: contract.ErrInvalidRequest}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+s.APIKey)
	for k, vs := range extra {
		httpReq.Header[k] = vs
	}
	for k, v := range s.Headers {
		httpReq.Header.Set(k, v)
	}
	client := s.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, s.transportError(ctx, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply))
	if err != nil {
		return nil, s.transportError(ctx, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, httpError(systemOneLabel, resp.StatusCode, data)
	}
	var reply wireReply
	if err := json.Unmarshal(data, &reply); err != nil {
		return nil, badReply(systemOneLabel, "%v", err)
	}
	if reply.Answers == nil {
		return nil, badReply(systemOneLabel, "no answers")
	}
	return &reply, nil
}

// transportError reports a failed send or read: the caller's cancellation as an error that
// wraps ctx.Err(), our own timeout as a retryable network error, and anything else as a
// network error.
func (s *SystemOne) transportError(ctx context.Context, err error) error {
	if cerr := ctx.Err(); cerr != nil {
		if errors.Is(cerr, context.DeadlineExceeded) && s.Timeout > 0 {
			return &contract.ProviderError{
				Message: fmt.Sprintf("%s request timed out after %s", systemOneLabel, s.Timeout), Code: contract.ErrNetwork, Retryable: true,
			}
		}
		return fmt.Errorf("%s: %w", systemOneLabel, cerr)
	}
	return networkError(systemOneLabel, err)
}

// parseAnswers reads the wire answers for every question of req, as pi's parseAnswers does.
func parseAnswers(req *contract.ClassifyRequest, raw map[string]json.RawMessage) (contract.Answers, error) {
	out := make(contract.Answers, len(req.Questions))
	for _, id := range slices.Sorted(maps.Keys(req.Questions)) {
		r, ok := raw[id]
		if !ok {
			return nil, badReply(systemOneLabel, "no answer for %s", id)
		}
		switch req.Questions[id].(type) {
		case *contract.ChoiceQuestion:
			var a struct {
				Type          string             `json:"type"`
				Choice        *string            `json:"choice"`
				Probabilities map[string]float64 `json:"probabilities"`
				Confidence    *float64           `json:"confidence"`
			}
			if err := json.Unmarshal(r, &a); err != nil || a.Type != "choice" || a.Choice == nil {
				return nil, badReply(systemOneLabel, "no choice answer for %s", id)
			}
			if a.Probabilities == nil {
				return nil, badReply(systemOneLabel, "no probabilities for %s", id)
			}
			if a.Confidence == nil {
				return nil, badReply(systemOneLabel, "no confidence for %s", id)
			}
			probs := make(map[string]float64, len(a.Probabilities))
			for k, p := range a.Probabilities {
				probs[k] = snapUnit(p)
			}
			out[id] = &contract.ChoiceAnswer{Choice: *a.Choice, Probabilities: probs, Confidence: snapUnit(*a.Confidence)}
		case *contract.ScoreQuestion:
			var a struct {
				Type       string   `json:"type"`
				Score      *float64 `json:"score"`
				Confidence *float64 `json:"confidence"`
			}
			if err := json.Unmarshal(r, &a); err != nil || a.Type != "score" || a.Score == nil {
				return nil, badReply(systemOneLabel, "no score answer for %s", id)
			}
			if a.Confidence == nil {
				return nil, badReply(systemOneLabel, "no confidence for %s", id)
			}
			out[id] = &contract.ScoreAnswer{Score: *a.Score, Confidence: snapUnit(*a.Confidence)}
		case *contract.BoolQuestion:
			var a struct {
				Type string   `json:"type"`
				Noul *float64 `json:"noul"`
			}
			if err := json.Unmarshal(r, &a); err != nil || a.Type != "noul" || a.Noul == nil {
				return nil, badReply(systemOneLabel, "no bool answer for %s", id)
			}
			out[id] = &contract.BoolAnswer{Probability: snapUnit(*a.Noul)}
		}
	}
	return out, nil
}

// snapUnit pulls a value that overshoots [0, 1] by float noise back into the range. Values
// further out are left for CheckAnswers to reject.
func snapUnit(x float64) float64 {
	const eps = 1e-6
	switch {
	case x < 0 && x > -eps:
		return 0
	case x > 1 && x < 1+eps:
		return 1
	}
	return x
}

// usage prices the reply's {input_tokens, output_tokens}, or returns nil when the reply has
// none, as pi does.
func (s *SystemOne) usage(raw json.RawMessage) *contract.Usage {
	if len(raw) == 0 {
		return nil
	}
	var u struct {
		Input  *float64 `json:"input_tokens"`
		Output *float64 `json:"output_tokens"`
	}
	if json.Unmarshal(raw, &u) != nil || (u.Input == nil && u.Output == nil) {
		return nil
	}
	count := func(p *float64) int64 {
		if p == nil || math.IsNaN(*p) || *p <= 0 {
			return 0
		}
		return int64(*p)
	}
	usage := &contract.Usage{InputTokens: count(u.Input), OutputTokens: count(u.Output)}
	usage.TotalTokens = usage.SumTokens()
	if s.Pricing != nil {
		c := s.Pricing.Cost(*usage)
		usage.Cost = &c
	}
	return usage
}
