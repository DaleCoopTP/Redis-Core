package glob

func Match(pattern, text string) bool {
	starPattern, starText := -1, 0
	p, t := 0, 0
	for t < len(text) {
		if p < len(pattern) && pattern[p] == '*' {
			starPattern, starText = p, t
			p++
			continue
		}
		if p < len(pattern) {
			if width, ok := matchByte(pattern[p:], text[t]); ok {
				p += width
				t++
				continue
			}
		}
		if starPattern < 0 {
			return false
		}
		starText++
		p, t = starPattern+1, starText
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}

func matchByte(pattern string, char byte) (width int, ok bool) {
	switch pattern[0] {
	case '?':
		return 1, true
	case '[':
		return matchClass(pattern, char)
	case '\\':
		if len(pattern) > 1 {
			return 2, pattern[1] == char
		}
	}
	return 1, pattern[0] == char
}

func matchClass(pattern string, char byte) (width int, ok bool) {
	i := 1
	negated := i < len(pattern) && pattern[i] == '^'
	if negated {
		i++
	}
	matched := false
	for i < len(pattern) && pattern[i] != ']' {
		if pattern[i] == '\\' && i+1 < len(pattern) {
			i++
		}
		low, high := pattern[i], pattern[i]
		if i+2 < len(pattern) && pattern[i+1] == '-' {
			high = pattern[i+2]
			i += 2
		}
		if low > high {
			low, high = high, low
		}
		matched = matched || low <= char && char <= high
		i++
	}
	return min(i+1, len(pattern)), matched != negated
}
