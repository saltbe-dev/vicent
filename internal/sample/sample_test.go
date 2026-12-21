package sample

import (
	"net/http/httptest"
	"testing"
)

func TestClean(t *testing.T) {
	l := Layer{
		Answers: []Answer{
			{Path: "/api/items?x=1", Body: "[]"},
			{Path: "/app.js", Type: "text/javascript", Body: "alert(1)"},
			{Path: "//evil.example/x", Body: "{}"},
			{Path: "/__vicent/pick.js", Body: "{}"},
			{Method: "TRACE", Path: "/a", Body: "{}"},
			{Path: "/big", Body: string(make([]byte, MaxBody+1))},
		},
		Cookies:  []Cookie{{Name: "session", Value: "sample"}, {Name: "vicent-epoch", Value: "x"}, {Name: "a b", Value: "x"}, {Name: "c", Value: "x;y"}},
		Services: []Service{{Port: 5432}, {Port: 22}, {Port: 7633}, {Port: 5432}},
	}
	l.Clean(func(p int) bool { return p == 7633 })
	if len(l.Answers) != 2 || l.Answers[0].Path != "/api/items" || l.Answers[1].Type != "application/json; charset=utf-8" {
		t.Errorf("answers: %+v", l.Answers)
	}
	if len(l.Cookies) != 1 || len(l.Services) != 1 || l.Services[0].Port != 5432 {
		t.Errorf("cookies %+v, services %+v", l.Cookies, l.Services)
	}
}

func TestMatch(t *testing.T) {
	list := []Answer{{Path: "/api/items/*", Body: "one"}, {Method: "GET", Path: "/api/items/7", Body: "seven"}}
	if a, _ := Match(list, "GET", "/api/items/7"); a.Body != "seven" {
		t.Errorf("exact first: %q", a.Body)
	}
	if a, ok := Match(list, "POST", "/api/items/3"); !ok || a.Body != "one" {
		t.Errorf("wildcard: %q", a.Body)
	}
	if _, ok := Match(list, "GET", "/api/items/3/more"); ok {
		t.Error("a wildcard matched more segments")
	}
	w := httptest.NewRecorder()
	list[0].Status, list[0].Type = 200, "application/json"
	list[0].Write(w, httptest.NewRequest("GET", "/", nil))
	if w.Header().Get(Header) == "" || w.Body.String() != "one" {
		t.Error("an answer is not marked as sample")
	}
}

func TestMerge(t *testing.T) {
	l := Layer{Answers: []Answer{{Method: "GET", Path: "/a", Body: "old"}}}
	l.Merge(Layer{Answers: []Answer{{Method: "GET", Path: "/a", Body: "new"}}, Cookies: []Cookie{{Name: "s", Value: "1"}}})
	if len(l.Answers) != 1 || l.Answers[0].Body != "new" || len(l.Cookies) != 1 {
		t.Errorf("%+v", l)
	}
}
