package skill

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func manifest(front, body string) ports.SkillFile {
	return ports.SkillFile{Path: ManifestFile, Content: []byte("---\n" + front + "---\n" + body)}
}

func code(t *testing.T, err error) string {
	t.Helper()
	var c *errcode.Error
	if !errors.As(err, &c) {
		t.Fatalf("want a coded error, got %v", err)
	}
	return c.Error()
}

func TestParseReadsTheManifest(t *testing.T) {
	pkg, err := Parse([]ports.SkillFile{
		{Path: ManifestFile, Content: []byte("\uFEFF---\r\nname: weekly-review\r\ndescription: '  Weekly. '\r\nversion: 1.0\r\nallowed-tools: tasks.list, notes.search\r\nlicense: MIT\r\n---\r\nDo it.\r\n")},
		{Path: "references/b.md", Content: []byte("b")},
		{Path: "a.txt", Content: []byte("a")},
		{Path: ".DS_Store", Content: []byte{0, 1}},
		{Path: "__MACOSX/a.txt", Content: []byte{0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := pkg.Manifest
	if m.Name != "weekly-review" || m.Description != "Weekly." || m.Version != "1.0" {
		t.Fatalf("manifest %+v", m)
	}
	if strings.Join(m.AllowedTools, " ") != "tasks.list notes.search" {
		t.Fatalf("tools %v", m.AllowedTools)
	}
	if pkg.Instructions != "Do it.\n" || strings.Join(pkg.Paths(), ",") != "a.txt,references/b.md" {
		t.Fatalf("instructions %q, resources %v", pkg.Instructions, pkg.Paths())
	}
}

func TestParseToolsAsAList(t *testing.T) {
	pkg, err := Parse([]ports.SkillFile{manifest("name: a\ndescription: d\nallowed-tools:\n  - tasks.list\n  - notes.read\n", "x")})
	if err != nil || strings.Join(pkg.Manifest.AllowedTools, ",") != "tasks.list,notes.read" {
		t.Fatalf("%v %v", pkg.Manifest.AllowedTools, err)
	}
	pkg, err = Parse([]ports.SkillFile{manifest("name: a\ndescription: d\nallowed-tools: ~\nversion: ~\n", "x")})
	if err != nil || pkg.Manifest.AllowedTools != nil || pkg.Manifest.Version != "" {
		t.Fatalf("%+v %v", pkg.Manifest, err)
	}
}

func TestParseRefusals(t *testing.T) {
	big := strings.Repeat("x", MaxFileSize+1)
	cases := map[string]struct {
		files []ports.SkillFile
		want  string
	}{
		"no front matter":   {[]ports.SkillFile{{Path: ManifestFile, Content: []byte("hello")}}, "skills.invalid_manifest field=front_matter"},
		"unclosed":          {[]ports.SkillFile{{Path: ManifestFile, Content: []byte("---\nname: a\n")}}, "skills.invalid_manifest field=front_matter"},
		"bad yaml":          {[]ports.SkillFile{manifest("name: [\n", "x")}, "skills.invalid_manifest field=front_matter"},
		"not utf-8":         {[]ports.SkillFile{{Path: ManifestFile, Content: []byte{0xff}}}, "skills.invalid_manifest field=front_matter"},
		"no name":           {[]ports.SkillFile{manifest("description: d\n", "x")}, "skills.invalid_manifest field=name"},
		"name not a string": {[]ports.SkillFile{manifest("name: [a]\ndescription: d\n", "x")}, "skills.invalid_manifest field=name"},
		"bad name":          {[]ports.SkillFile{manifest("name: A--b\ndescription: d\n", "x")}, "skills.invalid_name name=A--b"},
		"long description":  {[]ports.SkillFile{manifest("name: a\ndescription: "+strings.Repeat("d", 1025)+"\n", "x")}, "skills.invalid_manifest field=description"},
		"long version":      {[]ports.SkillFile{manifest("name: a\ndescription: d\nversion: "+strings.Repeat("1", 33)+"\n", "x")}, "skills.invalid_manifest field=version"},
		"tools map":         {[]ports.SkillFile{manifest("name: a\ndescription: d\nallowed-tools: {a: b}\n", "x")}, "skills.invalid_manifest field=allowed-tools"},
		"tools empty item":  {[]ports.SkillFile{manifest("name: a\ndescription: d\nallowed-tools: ['']\n", "x")}, "skills.invalid_manifest field=allowed-tools"},
		"empty body":        {[]ports.SkillFile{manifest("name: a\ndescription: d\n", " \n")}, "skills.invalid_manifest field=instructions"},
		"empty front":       {[]ports.SkillFile{{Path: ManifestFile, Content: []byte("---\n---\nbody")}}, "skills.invalid_manifest field=name"},
		"escape":            {[]ports.SkillFile{manifest("name: a\ndescription: d\n", "x"), {Path: "../x.md"}}, "skills.invalid_file path=../x.md"},
		"absolute":          {[]ports.SkillFile{{Path: "/etc/x.md"}}, "skills.invalid_file path=/etc/x.md"},
		"twice":             {[]ports.SkillFile{manifest("name: a\ndescription: d\n", "x"), {Path: "a.md"}, {Path: "./a.md"}}, "skills.invalid_file path=a.md"},
		"binary":            {[]ports.SkillFile{manifest("name: a\ndescription: d\n", "x"), {Path: "a.md", Content: []byte{'a', 0}}}, "skills.invalid_file path=a.md"},
		"big file":          {[]ports.SkillFile{manifest("name: a\ndescription: d\n", "x"), {Path: "a.md", Content: []byte(big)}}, "skills.too_large limit=file path=a.md"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(c.files)
			if got := code(t, err); !strings.HasPrefix(got, strings.Fields(c.want)[0]) || !strings.Contains(got, strings.Join(strings.Fields(c.want)[1:], " ")) {
				t.Fatalf("got %s, want %s", got, c.want)
			}
		})
	}
}

func TestParseLimitsOfTheWholeSkill(t *testing.T) {
	files := []ports.SkillFile{manifest("name: a\ndescription: d\n", "x")}
	for i := range MaxFiles {
		files = append(files, ports.SkillFile{Path: fmt.Sprintf("f%d.md", i)})
	}
	if got := code(t, second(Parse(files))); !strings.Contains(got, "limit=files") {
		t.Fatal(got)
	}
	files = []ports.SkillFile{manifest("name: a\ndescription: d\n", "x")}
	for i := range 9 {
		files = append(files, ports.SkillFile{Path: fmt.Sprintf("f%d.md", i), Content: []byte(strings.Repeat("x", MaxFileSize))})
	}
	if got := code(t, second(Parse(files))); !strings.Contains(got, "limit=total") {
		t.Fatal(got)
	}
}

func second[T any](_ T, err error) error { return err }

func TestSplit(t *testing.T) {
	front, body, ok := Split([]byte("---\nname: a\n---"))
	if !ok || front != "name: a\n" || body != "" {
		t.Fatalf("%q %q %v", front, body, ok)
	}
}

func TestValidName(t *testing.T) {
	for _, n := range []string{"a", "a-b", "a1-2b", strings.Repeat("a", 64)} {
		if ValidName(n) != nil {
			t.Errorf("%s refused", n)
		}
	}
	for _, n := range []string{"", "-a", "a-", "a--b", "A", "a_b", "a.b", strings.Repeat("a", 65)} {
		if ValidName(n) == nil {
			t.Errorf("%s accepted", n)
		}
	}
}
