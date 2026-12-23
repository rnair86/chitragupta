package domain

import (
	"reflect"
	"testing"
)

func TestMergeVariants(t *testing.T) {
	v := func(id, name string) SummaryVariant { return SummaryVariant{ID: id, Name: name, Summary: name} }
	a, b, c, d, e := v("a", "A"), v("b", "B"), v("c", "C"), v("d", "D"), v("e", "E")
	edited := v("b", "B2")
	for name, tc := range map[string]struct{ stored, sent, want []SummaryVariant }{
		"nothing sent keeps all":       {[]SummaryVariant{a, b}, []SummaryVariant{}, []SummaryVariant{a, b}},
		"partial keeps places":         {[]SummaryVariant{a, b, c}, []SummaryVariant{edited}, []SummaryVariant{a, edited, c}},
		"partial appends new in order": {[]SummaryVariant{a, b, c}, []SummaryVariant{e, c, d}, []SummaryVariant{a, b, c, e, d}},
		"complete sets the order":      {[]SummaryVariant{a, b, c}, []SummaryVariant{c, d, a, edited}, []SummaryVariant{c, d, a, edited}},
		"no stored variants":           {nil, []SummaryVariant{b, a}, []SummaryVariant{b, a}},
		"both empty":                   {nil, nil, []SummaryVariant{}},
	} {
		if got := MergeVariants(tc.stored, tc.sent); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s = %+v, want %+v", name, got, tc.want)
		}
	}
}
