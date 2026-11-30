// Package dotenv is node's .env parser (src/node_dotenv.cc), for process.loadEnvFile and
// util.parseEnv.
package dotenv

import (
	"sort"
	"strings"
)

// Entry is a variable of a .env file.
type Entry struct{ Key, Value string }

// Parse is Dotenv::ParseContent: the variables of content in key order, as node's store (a
// std::map) keeps them; a key given twice keeps its last value.
func Parse(content string) []Entry {
	store := map[string]string{}
	lines := strings.ReplaceAll(content, "\r", "")
	c := trimSpaces(lines)
	for len(c) > 0 {
		if c[0] == '\n' || c[0] == '#' {
			if nl := strings.IndexByte(c, '\n'); nl >= 0 {
				c = c[nl+1:]
				continue
			}
		}
		equal := strings.IndexByte(c, '=')
		if equal < 0 {
			break
		}
		key := trimSpaces(c[:equal])
		c = c[equal+1:]
		if len(c) == 0 || c[0] == '\n' {
			store[key] = ""
			continue
		}
		c = trimSpaces(c)
		if key == "" {
			break
		}
		key = strings.TrimPrefix(key, "export ")
		if len(c) == 0 {
			store[key] = ""
			break
		}
		if c[0] == '"' {
			if closing := strings.IndexByte(c[1:], '"'); closing >= 0 {
				closing++
				store[key] = strings.ReplaceAll(c[1:closing], `\n`, "\n")
				if nl := strings.IndexByte(c[closing+1:], '\n'); nl >= 0 {
					c = c[closing+1+nl:]
				}
				continue
			}
		}
		if q := c[0]; q == '\'' || q == '"' || q == '`' {
			closing := strings.IndexByte(c[1:], q)
			if closing < 0 {
				if nl := strings.IndexByte(c, '\n'); nl >= 0 {
					store[key] = c[:nl]
					c = c[nl:]
				}
			} else {
				closing++
				store[key] = c[1:closing]
				if nl := strings.IndexByte(c[closing+1:], '\n'); nl >= 0 {
					c = c[closing+1+nl:]
				}
			}
			continue
		}
		var value string
		if nl := strings.IndexByte(c, '\n'); nl >= 0 {
			value = c[:nl]
			if hash := strings.IndexByte(value, '#'); hash >= 0 {
				value = c[:hash]
			}
			c = c[nl:]
		} else {
			value = c
		}
		store[key] = trimSpaces(value)
	}
	out := make([]Entry, 0, len(store))
	for k, v := range store {
		out = append(out, Entry{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func trimSpaces(s string) string { return strings.Trim(s, " \t\n") }
