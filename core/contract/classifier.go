package contract

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
)

// Classifier types follow pi's ClassifierQuestion, ClassifierContext, ClassifierAnswer and
// ClassifierResult (pi/packages/ai/src/types.ts at ab74d4624) field for field, so decision
// records and fixtures read the same in both. Larp's extras are optional fields pi ignores.

// QuestionType discriminates questions and answers in JSON (the "type" field).
type QuestionType string

// Question and answer types.
const (
	// QuestionChoice picks one option from a set.
	QuestionChoice QuestionType = "choice"
	// QuestionScore places the state on an ordered scale.
	QuestionScore QuestionType = "score"
	// QuestionBool asks a yes/no question and answers with a probability.
	QuestionBool QuestionType = "bool"
)

// Question is a classifier question: *ChoiceQuestion, *ScoreQuestion or *BoolQuestion.
//
// The set is closed: only this package can add variants. Decode one with UnmarshalQuestion,
// or use Questions, which decodes itself.
type Question interface {
	// QuestionType returns the question's discriminator.
	QuestionType() QuestionType
	// Validate reports whether the question is well formed (instructions and criteria set).
	Validate() error
	isQuestion()
}

// ChoiceQuestion asks for one option. Criteria maps each option to its description.
type ChoiceQuestion struct {
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria"`
}

// ScoreQuestion asks where the state sits on an ordered scale. Criteria lists the levels from
// lowest to highest; the answer's score is a position on that list (0 is the first level).
type ScoreQuestion struct {
	Instructions string   `json:"instructions"`
	Criteria     []string `json:"criteria"`
}

// BoolQuestion asks a yes/no question.
type BoolQuestion struct {
	Instructions string       `json:"instructions"`
	Criteria     BoolCriteria `json:"criteria"`
}

// BoolCriteria describes what true and false mean for a BoolQuestion.
type BoolCriteria struct {
	True  string `json:"true"`
	False string `json:"false"`
}

// QuestionType implements Question.
func (*ChoiceQuestion) QuestionType() QuestionType { return QuestionChoice }

// QuestionType implements Question.
func (*ScoreQuestion) QuestionType() QuestionType { return QuestionScore }

// QuestionType implements Question.
func (*BoolQuestion) QuestionType() QuestionType { return QuestionBool }

func (*ChoiceQuestion) isQuestion() {}
func (*ScoreQuestion) isQuestion()  {}
func (*BoolQuestion) isQuestion()   {}

// Validate implements Question: instructions and at least two options, none empty.
func (q *ChoiceQuestion) Validate() error {
	if q.Instructions == "" {
		return errors.New("choice question: empty instructions")
	}
	if len(q.Criteria) < 2 {
		return errors.New("choice question: needs at least two options")
	}
	for opt := range q.Criteria {
		if opt == "" {
			return errors.New("choice question: empty option name")
		}
	}
	return nil
}

// Validate implements Question: instructions and at least two levels, none empty.
func (q *ScoreQuestion) Validate() error {
	if q.Instructions == "" {
		return errors.New("score question: empty instructions")
	}
	if len(q.Criteria) < 2 {
		return errors.New("score question: needs at least two levels")
	}
	if slices.Contains(q.Criteria, "") {
		return errors.New("score question: empty level")
	}
	return nil
}

// Validate implements Question: instructions and both descriptions.
func (q *BoolQuestion) Validate() error {
	if q.Instructions == "" {
		return errors.New("bool question: empty instructions")
	}
	if q.Criteria.True == "" || q.Criteria.False == "" {
		return errors.New("bool question: criteria need both true and false")
	}
	return nil
}

// MarshalJSON adds the "type" discriminator.
func (q ChoiceQuestion) MarshalJSON() ([]byte, error) {
	type plain ChoiceQuestion
	return marshalTagged("type", string(QuestionChoice), plain(q))
}

// MarshalJSON adds the "type" discriminator.
func (q ScoreQuestion) MarshalJSON() ([]byte, error) {
	type plain ScoreQuestion
	return marshalTagged("type", string(QuestionScore), plain(q))
}

// MarshalJSON adds the "type" discriminator.
func (q BoolQuestion) MarshalJSON() ([]byte, error) {
	type plain BoolQuestion
	return marshalTagged("type", string(QuestionBool), plain(q))
}

// UnmarshalQuestion decodes one question using its "type" field.
func UnmarshalQuestion(data []byte) (Question, error) {
	kind, err := peekString(data, "type")
	if err != nil {
		return nil, fmt.Errorf("question: %w", err)
	}
	var q Question
	switch QuestionType(kind) {
	case QuestionChoice:
		var p struct {
			Instructions string            `json:"instructions"`
			Criteria     map[string]string `json:"criteria"`
		}
		err = json.Unmarshal(data, &p)
		q = &ChoiceQuestion{Instructions: p.Instructions, Criteria: p.Criteria}
	case QuestionScore:
		var p struct {
			Instructions string   `json:"instructions"`
			Criteria     []string `json:"criteria"`
		}
		err = json.Unmarshal(data, &p)
		q = &ScoreQuestion{Instructions: p.Instructions, Criteria: p.Criteria}
	case QuestionBool:
		var p struct {
			Instructions string       `json:"instructions"`
			Criteria     BoolCriteria `json:"criteria"`
		}
		err = json.Unmarshal(data, &p)
		q = &BoolQuestion{Instructions: p.Instructions, Criteria: p.Criteria}
	default:
		return nil, fmt.Errorf("question: unknown type %q", kind)
	}
	if err != nil {
		return nil, fmt.Errorf("question %q: %w", kind, err)
	}
	return q, nil
}

// Questions maps question IDs to questions and decodes itself from JSON.
type Questions map[string]Question

// UnmarshalJSON decodes each question with UnmarshalQuestion.
func (qs *Questions) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	out := make(Questions, len(raw))
	for id, r := range raw {
		q, err := UnmarshalQuestion(r)
		if err != nil {
			return fmt.Errorf("questions[%q]: %w", id, err)
		}
		out[id] = q
	}
	*qs = out
	return nil
}

// Answer is a classifier answer: *ChoiceAnswer, *ScoreAnswer or *BoolAnswer, matching its
// question's type. Use Confidence for one number that works for every type.
//
// The set is closed: only this package can add variants. Decode one with UnmarshalAnswer, or
// use Answers, which decodes itself.
type Answer interface {
	// AnswerType returns the answer's discriminator (the type of the question it answers).
	AnswerType() QuestionType
	isAnswer()
}

// ChoiceAnswer is the option picked, the probability of every option, and the backend's
// confidence in the pick.
type ChoiceAnswer struct {
	Choice        string             `json:"choice"`
	Probabilities map[string]float64 `json:"probabilities"`
	Confidence    float64            `json:"confidence"`
}

// ScoreAnswer is a position on the question's scale (0 is the first level; it may be
// fractional) and the backend's confidence in it.
type ScoreAnswer struct {
	Score      float64 `json:"score"`
	Confidence float64 `json:"confidence"`
}

// BoolAnswer is the probability that the answer is true.
type BoolAnswer struct {
	Probability float64 `json:"probability"`
}

// AnswerType implements Answer.
func (*ChoiceAnswer) AnswerType() QuestionType { return QuestionChoice }

// AnswerType implements Answer.
func (*ScoreAnswer) AnswerType() QuestionType { return QuestionScore }

// AnswerType implements Answer.
func (*BoolAnswer) AnswerType() QuestionType { return QuestionBool }

func (*ChoiceAnswer) isAnswer() {}
func (*ScoreAnswer) isAnswer()  {}
func (*BoolAnswer) isAnswer()   {}

// Confidence returns one confidence in [0, 1] for any answer, for comparing against a
// policy's confidence floor: the stated confidence for choice and score answers, and
// max(p, 1-p) for a bool answer. A nil answer has confidence 0.
func Confidence(a Answer) float64 {
	switch a := a.(type) {
	case *ChoiceAnswer:
		return a.Confidence
	case *ScoreAnswer:
		return a.Confidence
	case *BoolAnswer:
		return math.Max(a.Probability, 1-a.Probability)
	default:
		return 0
	}
}

// MarshalJSON adds the "type" discriminator.
func (a ChoiceAnswer) MarshalJSON() ([]byte, error) {
	type plain ChoiceAnswer
	return marshalTagged("type", string(QuestionChoice), plain(a))
}

// MarshalJSON adds the "type" discriminator.
func (a ScoreAnswer) MarshalJSON() ([]byte, error) {
	type plain ScoreAnswer
	return marshalTagged("type", string(QuestionScore), plain(a))
}

// MarshalJSON adds the "type" discriminator.
func (a BoolAnswer) MarshalJSON() ([]byte, error) {
	type plain BoolAnswer
	return marshalTagged("type", string(QuestionBool), plain(a))
}

// UnmarshalAnswer decodes one answer using its "type" field.
func UnmarshalAnswer(data []byte) (Answer, error) {
	kind, err := peekString(data, "type")
	if err != nil {
		return nil, fmt.Errorf("answer: %w", err)
	}
	var a Answer
	switch QuestionType(kind) {
	case QuestionChoice:
		var p struct {
			Choice        string             `json:"choice"`
			Probabilities map[string]float64 `json:"probabilities"`
			Confidence    float64            `json:"confidence"`
		}
		err = json.Unmarshal(data, &p)
		a = &ChoiceAnswer{Choice: p.Choice, Probabilities: p.Probabilities, Confidence: p.Confidence}
	case QuestionScore:
		var p struct {
			Score      float64 `json:"score"`
			Confidence float64 `json:"confidence"`
		}
		err = json.Unmarshal(data, &p)
		a = &ScoreAnswer{Score: p.Score, Confidence: p.Confidence}
	case QuestionBool:
		var p struct {
			Probability float64 `json:"probability"`
		}
		err = json.Unmarshal(data, &p)
		a = &BoolAnswer{Probability: p.Probability}
	default:
		return nil, fmt.Errorf("answer: unknown type %q", kind)
	}
	if err != nil {
		return nil, fmt.Errorf("answer %q: %w", kind, err)
	}
	return a, nil
}

// Answers maps question IDs to answers and decodes itself from JSON.
type Answers map[string]Answer

// UnmarshalJSON decodes each answer with UnmarshalAnswer.
func (as *Answers) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	out := make(Answers, len(raw))
	for id, r := range raw {
		a, err := UnmarshalAnswer(r)
		if err != nil {
			return fmt.Errorf("answers[%q]: %w", id, err)
		}
		out[id] = a
	}
	*as = out
	return nil
}

// MarshalJSON encodes nil as {}, as pi always writes answers.
func (as Answers) MarshalJSON() ([]byte, error) {
	if as == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(map[string]Answer(as))
}

// ClassifyRequest is what a classifier judges: a state and the questions to answer about it
// (pi's ClassifierContext).
type ClassifyRequest struct {
	// State is the JSON object the questions are about.
	State json.RawMessage `json:"state"`
	// Images are judged together with State. Only backends whose model accepts images
	// support them; others fail the request.
	Images []*ImageBlock `json:"images,omitempty"`
	// Questions maps question IDs to questions. A backend answers every one.
	Questions Questions `json:"questions"`
}

// Validate reports whether the request can be sent: State is a JSON object and there is at
// least one question, each well formed.
func (r *ClassifyRequest) Validate() error {
	if !isJSONObject(r.State) {
		return errors.New("classify request: state must be a JSON object")
	}
	if len(r.Questions) == 0 {
		return errors.New("classify request: no questions")
	}
	for _, id := range sortedKeys(r.Questions) {
		q := r.Questions[id]
		if q == nil {
			return fmt.Errorf("classify request: question %q is nil", id)
		}
		if err := q.Validate(); err != nil {
			return fmt.Errorf("classify request: question %q: %w", id, err)
		}
	}
	return nil
}

// CheckAnswers reports whether answers answer every question of the request with an answer
// of the question's type and values in range: a choice among the options, probabilities and
// confidences in [0, 1], a score within the scale. Every backend checks its answers with it.
func (r *ClassifyRequest) CheckAnswers(answers Answers) error {
	for _, id := range sortedKeys(r.Questions) {
		q := r.Questions[id]
		a, ok := answers[id]
		if !ok || a == nil {
			return fmt.Errorf("question %q: no answer", id)
		}
		if a.AnswerType() != q.QuestionType() {
			return fmt.Errorf("question %q: %s answer to a %s question", id, a.AnswerType(), q.QuestionType())
		}
		if err := checkAnswer(q, a); err != nil {
			return fmt.Errorf("question %q: %w", id, err)
		}
	}
	for id := range answers {
		if _, ok := r.Questions[id]; !ok {
			return fmt.Errorf("answer %q: no such question", id)
		}
	}
	return nil
}

func checkAnswer(q Question, a Answer) error {
	switch a := a.(type) {
	case *ChoiceAnswer:
		cq := q.(*ChoiceQuestion)
		if _, ok := cq.Criteria[a.Choice]; !ok {
			return fmt.Errorf("choice %q is not an option", a.Choice)
		}
		for opt, p := range a.Probabilities {
			if _, ok := cq.Criteria[opt]; !ok {
				return fmt.Errorf("probability for unknown option %q", opt)
			}
			if !unit(p) {
				return fmt.Errorf("probability of %q is %v, not in [0, 1]", opt, p)
			}
		}
		if !unit(a.Confidence) {
			return fmt.Errorf("confidence %v not in [0, 1]", a.Confidence)
		}
	case *ScoreAnswer:
		sq := q.(*ScoreQuestion)
		if math.IsNaN(a.Score) || a.Score < 0 || a.Score > float64(len(sq.Criteria)-1) {
			return fmt.Errorf("score %v outside the scale [0, %d]", a.Score, len(sq.Criteria)-1)
		}
		if !unit(a.Confidence) {
			return fmt.Errorf("confidence %v not in [0, 1]", a.Confidence)
		}
	case *BoolAnswer:
		if !unit(a.Probability) {
			return fmt.Errorf("probability %v not in [0, 1]", a.Probability)
		}
	}
	return nil
}

func unit(x float64) bool { return x >= 0 && x <= 1 }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ClassifierStopReason says how a classification ended (pi's ClassifierStopReason).
type ClassifierStopReason string

// Classifier stop reasons.
const (
	ClassifierStop    ClassifierStopReason = "stop"
	ClassifierError   ClassifierStopReason = "error"
	ClassifierAborted ClassifierStopReason = "aborted"
)

// ClassifyResult is a classifier's answers and how they were produced (pi's
// ClassifierResult, plus larp's optional DurationMs, Uncalibrated and Sources).
type ClassifyResult struct {
	// API names the wire protocol, as in pi ("typesafe-system-one", "llama-cpp-classify", …;
	// larp's chat-model fallback uses "chat").
	API string `json:"api"`
	// Provider and Model name the backend that answered.
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Answers answers every question of the request on success.
	Answers Answers `json:"answers"`
	// Usage is token usage and cost, when the backend reports token counts.
	Usage *Usage `json:"usage,omitempty"`
	// StopReason is "stop" on success. A Classifier reports failures as an error instead, so
	// "error" and "aborted" appear only in records kept for analysis.
	StopReason   ClassifierStopReason `json:"stopReason"`
	ErrorMessage string               `json:"errorMessage,omitempty"`
	// Timestamp is Unix time in milliseconds, when the request started.
	Timestamp int64 `json:"timestamp"`
	// DurationMs is the time the request took (larp extra).
	DurationMs int64 `json:"durationMs,omitempty"`
	// Uncalibrated reports that the probabilities are the model's own stated numbers, not
	// measured ones (the chat-model fallback), so policy can apply a stricter floor (larp
	// extra). It applies to answers without an entry in Sources.
	Uncalibrated bool `json:"uncalibrated,omitempty"`
	// Sources says which backend answered each question when several did (a tiered
	// classifier; larp extra). Questions without an entry were answered by API, Provider and
	// Model above.
	Sources map[string]AnswerSource `json:"sources,omitempty"`
}

// AnswerSource is the backend that answered one question of a tiered classification.
type AnswerSource struct {
	// Tier is the backend's position in the tier list, from 0.
	Tier     int    `json:"tier"`
	API      string `json:"api"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Uncalibrated is as in ClassifyResult.
	Uncalibrated bool `json:"uncalibrated,omitempty"`
}

// Calibrated reports whether the answer to question has calibrated probabilities: its
// source's flag when Sources has one, else the result's.
func (r *ClassifyResult) Calibrated(question string) bool {
	if s, ok := r.Sources[question]; ok {
		return !s.Uncalibrated
	}
	return !r.Uncalibrated
}

// Classifier answers classifier questions: a decision-model server, an on-device model, a
// chat model prompted for JSON, or a tier of them.
//
// Contract:
//   - On success, return a result whose Answers pass req.CheckAnswers, with StopReason
//     "stop". Never return partial answers with a nil error.
//   - Report every failure (bad request, auth, rate limit, timeout, malformed reply) as a
//     non-nil error and a nil result. When ctx is cancelled, return promptly with an error
//     that wraps ctx.Err().
//   - req is owned by the caller and must not be modified. Classify must be safe to call
//     from several goroutines.
type Classifier interface {
	Classify(ctx context.Context, req *ClassifyRequest) (*ClassifyResult, error)
}
