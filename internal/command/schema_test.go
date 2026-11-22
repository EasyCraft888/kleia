package command_test

import (
	"context"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
)

const pathSchema = `{
	"type": "object",
	"properties": {"path": {"type": "string", "minLength": 1}},
	"required": ["path"],
	"additionalProperties": false
}`

func TestInvalidArgsRejectedBeforeRun(t *testing.T) {
	h := commandtest.NewHandler("files.read")
	h.Schema = pathSchema
	cmd, err := newCore(t).Wrap(h)
	if err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string]string{
		"JSON invalide":     `{"path":`,
		"champ manquant":    `{}`,
		"mauvais type":      `{"path": 3}`,
		"champ inattendu":   `{"path": "a", "x": 1}`,
		"arguments absents": ``,
		"valeur non objet":  `"a"`,
		"deux valeurs JSON": `{"path":"a"} {"path":"b"}`,
	} {
		t.Run(name, func(t *testing.T) {
			res, err := cmd.Execute(context.Background(), command.Invocation{}, []byte(args))
			if err != nil {
				t.Fatal(err)
			}
			if res.Status != command.StatusInvalidArgs || res.Note == "" {
				t.Errorf("result = %+v", res)
			}
		})
	}
	if n := len(h.Calls()); n != 0 {
		t.Fatalf("handler called %d times with invalid arguments", n)
	}
	res, err := cmd.Execute(context.Background(), command.Invocation{}, []byte(`{"path":"a.txt"}`))
	if err != nil || res.Status != command.StatusSuccess {
		t.Fatalf("valid arguments refused: %+v, %v", res, err)
	}
}

func TestWrapRejectsInvalidSchema(t *testing.T) {
	for name, schema := range map[string]string{
		"not an object":       `{"type": "string"}`,
		"JSON invalide":       `{"type":`,
		"badly typed keyword": `{"type": "object", "required": "path"}`,
		"external reference":  `{"type": "object", "$ref": "https://example.com/s.json"}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := commandtest.NewHandler("test.a")
			h.Schema = schema
			if _, err := newCore(t).Wrap(h); err == nil {
				t.Error("invalid schema accepted")
			}
		})
	}
}
