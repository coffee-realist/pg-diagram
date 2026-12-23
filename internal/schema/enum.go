package schema

import "strings"

// EnumLabels returns the labels of the enum a column type names, or nil.
// Column types print enums of public without the schema ("order_status")
// and arrays with "[]"; Enums keys are always "schema.type" with both names
// unquoted. A type still quoted as format_type prints it ("Mood",
// "Billing".status) is also looked up unquoted, see UnquoteType.
func (s *Schema) EnumLabels(columnType string) []string {
	t := strings.TrimSuffix(columnType, "[]")
	if labels := s.enumLabels(t); labels != nil {
		return labels
	}
	// Already unquoted names may contain quotes, so unquote only on a miss.
	if u := UnquoteType(t); u != t {
		return s.enumLabels(u)
	}
	return nil
}

func (s *Schema) enumLabels(t string) []string {
	if labels, ok := s.Enums[t]; ok {
		return labels
	}
	if !strings.Contains(t, ".") {
		return s.Enums["public."+t]
	}
	return nil
}
