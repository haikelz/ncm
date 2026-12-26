package focus

import "testing"

func TestInstallKeepsOtherExtensions(t *testing.T) {
	const own = "'ncm-focus@haikelz.github.io'"

	for list, want := range map[string]string{
		"@as []\n":             "[" + own + "]",
		"['a@b', 'c@d']\n":     "['a@b', 'c@d', " + own + "]",
		"['a@b', " + own + "]": "['a@b', " + own + "]",
	} {
		if got, _ := withExtension(list); got != want {
			t.Errorf("%q becomes %s, want %s", list, got, want)
		}
	}
}
