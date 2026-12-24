package pgast

import (
	"encoding/json"
	"testing"
)

// TestHelpersJSON checks that the helpers build the nodes libpg_query
// writes for the same SQL.
func TestHelpersJSON(t *testing.T) {
	for _, tc := range []struct {
		node *Node
		want string
	}{
		{MakeStrNode("a"), `{"String":{"sval":"a"}}`},
		{MakeAConstStrNode("x", 5), `{"A_Const":{"sval":{"sval":"x"},"location":5}}`},
		{MakeIntNode(3), `{"Integer":{"ival":3}}`},
		{MakeAConstIntNode(0, 7), `{"A_Const":{"ival":{},"location":7}}`},
		{MakeListNode([]*Node{MakeIntNode(1)}), `{"List":{"items":[{"Integer":{"ival":1}}]}}`},
		{
			MakeResTargetNodeWithVal(MakeColumnRefNode([]*Node{MakeStrNode("c")}, 2), -1),
			`{"ResTarget":{"val":{"ColumnRef":{"fields":[{"String":{"sval":"c"}}],"location":2}},"location":-1}}`,
		},
	} {
		got, err := json.Marshal(tc.node)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}
