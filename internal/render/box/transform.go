package box

import styles "github.com/elsebrowser/else/internal/css/style"

func (br *breaker) transform(s *styles.Inherited, text string) string {
	// Breaking a multi-character text node into words must not turn
	// individual letters into mathematical identifiers.
	if s.TextTransform == "math-auto" && br.run.box.Text != text {
		br.lettered = styles.EndsWordRun(text)
		return text
	}
	text, br.lettered = s.TransformRun(text, br.lettered)
	return text
}
