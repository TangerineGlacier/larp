package task

import (
	"reflect"
	"testing"
)

func TestTopWords(t *testing.T) {
	text := "The cat and the hat. THE end; a Cat, a bat!"
	want := []WordCount{{"the", 3}, {"a", 2}, {"cat", 2}, {"and", 1}}
	if got := TopWords(text, 4); !reflect.DeepEqual(got, want) {
		t.Errorf("TopWords = %v, want %v", got, want)
	}
	if got := TopWords("one", 5); !reflect.DeepEqual(got, []WordCount{{"one", 1}}) {
		t.Errorf("few words: %v", got)
	}
	if got := TopWords("it's ok", 3); !reflect.DeepEqual(got, []WordCount{{"it", 1}, {"ok", 1}, {"s", 1}}) {
		t.Errorf("apostrophe: %v", got)
	}
}
