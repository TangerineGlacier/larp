package task

// Port reads the port from a config text, defaulting to 8080.
func Port(text string) (string, error) {
	c, err := ParseConfig(text)
	if err != nil {
		return "", err
	}
	if p, ok := c["port"]; ok {
		return p, nil
	}
	return "8080", nil
}
