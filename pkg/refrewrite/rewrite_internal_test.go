package refrewrite

import (
	"math/rand"
	"strings"
	"testing"
)

// TestLiteralRewriterEquivalence asserts the fast literal scanner produces
// byte-identical output to the retired regex implementation.
func TestLiteralRewriterEquivalence(t *testing.T) {
	names := map[string]bool{"Actor1": true, "bg_forest 2": true, "Tile.1": true, "A": true, "timpani-mvv": true}
	cases := []string{
		`"Actor1.png"`,
		`'actor1.png'`,
		`loadPicture("ACTOR1.PNG")`,
		`img/actors/Actor1.png`,
		`"bg_forest 2.jpg"`,
		`"Tile.1.png"`,  // name containing a dot
		`"Actor1.jpeg"`, // jpeg tie with jpg
		`"Actor1.jpg"`,
		`"NotActor1.png"`, // name not in set (prefix overlap)
		`"Actor1.pngX"`,   // bad trailer
		`"Actor1.png" extra`,
		`x=Actor1.png;`,
		`(Actor1.png)`,
		`[Actor1.png]`,
		`{Actor1.png}`,
		`Actor1.png`,  // no prefix → no match
		`"Actor1.png`, // no closing quote; trailer " is a delim → match
		`"timpani-mvv.png"`,
		`"a"Actor1.png"b"`, // prefix is a quote
		`  Actor1.png`,
		`Actor1.pngjpeg`, // png followed by jpeg text: trailer 'j' not delim → no match at png
		`"Actor1.JPEG"`,
		`"Actor1.png"` + "\n",
	}
	for _, in := range cases {
		want, wn := rewriteLiteralsRegex(in, names)
		got, gn := newLiteralRewriter(names).rewrite(in)
		if got != want || gn != wn {
			t.Errorf("in=%q\n scanner=%q (%d)\n regex   =%q (%d)", in, got, gn, want, wn)
		}
	}
}

// randomized equivalence: names of varied shapes dropped into random contexts
func TestLiteralRewriterEquivalenceRandom(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	base := []string{"Actor1", "bg_2", "U", "Tile.1", "long_name-with.mixed", "X  Y"}
	chars := []byte(`"' /=,(:.)pngjpegyYX[]{};}
	`)
	for iter := 0; iter < 400; iter++ {
		names := map[string]bool{}
		for _, b := range base {
			if rng.Intn(2) == 0 {
				names[b] = true
			}
		}
		if len(names) == 0 {
			names["Actor1"] = true
		}
		var sb strings.Builder
		for i := 0; i < 40; i++ {
			if rng.Intn(3) == 0 {
				n := base[rng.Intn(len(base))]
				if rng.Intn(2) == 0 {
					n = strings.ToUpper(n[:1]) + n[1:]
				}
				sb.WriteString(n)
				sb.WriteString([]string{".png", ".jpg", ".jpeg", ".png"}[rng.Intn(4)])
			} else {
				sb.WriteByte(chars[rng.Intn(len(chars))])
			}
		}
		in := sb.String()
		want, wn := rewriteLiteralsRegex(in, names)
		got, gn := newLiteralRewriter(names).rewrite(in)
		if got != want || gn != wn {
			t.Fatalf("iter=%d names=%v\n in=%q\n scanner=%q (%d)\n regex   =%q (%d)", iter, names, in, got, gn, want, wn)
		}
	}
}
