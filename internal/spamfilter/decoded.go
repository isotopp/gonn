package spamfilter

import "gonn/internal/articletext"

// parts returns the decoded body. It is worked out once.
func (s *subject) parts() []articletext.Part {
	if !s.decoded {
		s.decoded, s.body = true, articletext.Decode(s.Raw, "").Parts
	}
	return s.body
}
