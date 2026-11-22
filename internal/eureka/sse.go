package eureka

import (
	"bufio"
	"io"
	"strings"
)

type event struct {
	Name, Data string
}

func readEvents(r io.Reader, fn func(event) (bool, error)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	var name string
	var data []string
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			if name != "" || data != nil {
				if name == "" {
					name = "message"
				}
				stop, err := fn(event{Name: name, Data: strings.Join(data, "\n")})
				if stop || err != nil {
					return err
				}
			}
			name, data = "", nil
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			name = value
		case "data":
			data = append(data, value)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}
