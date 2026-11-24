package bodyjson

import (
	"strconv"
	"strings"
)

var inputPointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

// The filter's existing path encodes length-prefixed member names and array
// indices for presence and date state. Convert it only when reporting a rejection.
func inputPointer(path, key string) string {
	var pointer strings.Builder
	for remaining := strings.TrimPrefix(path, "$"); len(remaining) > 1; {
		part := remaining[2:]
		if remaining[1] == 'i' {
			index, rest, _ := strings.Cut(part, "/")
			pointer.WriteByte('/')
			pointer.WriteString(index)
			remaining = ""
			if rest != "" {
				remaining = "/" + rest
			}
			continue
		}
		size, member, _ := strings.Cut(part, ":")
		length, _ := strconv.Atoi(size)
		pointer.WriteByte('/')
		pointer.WriteString(inputPointerEscaper.Replace(member[:length]))
		remaining = member[length:]
	}
	pointer.WriteByte('/')
	pointer.WriteString(inputPointerEscaper.Replace(key))
	return pointer.String()
}
