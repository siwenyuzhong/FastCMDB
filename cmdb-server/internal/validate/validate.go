package validate

import "strings"

type Rule struct {
	Field    string
	Required bool
	MaxLen   int
	MinLen   int
	Pattern  string
	Message  string
}

type Errors map[string]string

func (e Errors) HasErrors() bool {
	return len(e) > 0
}

func Validate(data map[string]interface{}, rules []Rule) Errors {
	errs := make(Errors)
	for _, rule := range rules {
		val, ok := data[rule.Field]
		if !ok || val == nil {
			if rule.Required {
				msg := rule.Message
				if msg == "" {
					msg = rule.Field + " 不能为空"
				}
				errs[rule.Field] = msg
			}
			continue
		}
		strVal, ok := val.(string)
		if !ok {
			continue
		}
		strVal = strings.TrimSpace(strVal)
		if rule.Required && strVal == "" {
			msg := rule.Message
			if msg == "" {
				msg = rule.Field + " 不能为空"
			}
			errs[rule.Field] = msg
			continue
		}
		if rule.MinLen > 0 && len(strVal) < rule.MinLen {
			errs[rule.Field] = rule.Field + " 长度不能少于 " + itoa(rule.MinLen) + " 个字符"
		}
		if rule.MaxLen > 0 && len(strVal) > rule.MaxLen {
			errs[rule.Field] = rule.Field + " 长度不能超过 " + itoa(rule.MaxLen) + " 个字符"
		}
	}
	return errs
}

func Required(field, message string) Rule {
	return Rule{Field: field, Required: true, Message: message}
}

func MaxLen(field string, max int) Rule {
	return Rule{Field: field, MaxLen: max}
}

func MinLen(field string, min int) Rule {
	return Rule{Field: field, MinLen: min}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
