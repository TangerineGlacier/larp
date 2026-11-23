package task

// WordCount is a word and how often it occurs.
type WordCount struct {
	Word  string
	Count int
}

// TopWords returns the n most frequent words in text. Words are runs of letters, compared
// without case (reported in lower case). Ties are broken alphabetically. Fewer than n words
// gives them all.
func TopWords(text string, n int) []WordCount {
	return nil
}
