package recipemd

import (
	"reflect"
	"strings"
	"testing"
)

func fptr(v float64) *float64 { return &v }

func TestParserParseAmountStringRanges(t *testing.T) {
	tests := []struct {
		input  string
		factor float64
		max    *float64
		unit   *string
	}{
		// Valid range forms.
		{"1-2 cups", 1, fptr(2), new("cups")},
		{"1-2", 1, fptr(2), nil},
		{"1.5-2.5 l", 1.5, fptr(2.5), new("l")},
		{"1,5-2,5 l", 1.5, fptr(2.5), new("l")},
		{"1/2-3/4 tsp", 0.5, fptr(0.75), new("tsp")},
		{"1 1/2-2 cups", 1.5, fptr(2), new("cups")},
		{"1-2 1/2 cups", 1, fptr(2.5), new("cups")},
		{"½-1 cup", 0.5, fptr(1), new("cup")},
		{"1-1 ½ cups", 1, fptr(1.5), new("cups")},
		{"7-6 g", 7, fptr(6), new("g")}, // order is not checked
		// The minus sign applies to the lower bound only.
		{"-1-2 g", -1, fptr(2), new("g")},
		// Only one dash is consumed; the rest is unit text.
		{"1-2-3 cups", 1, fptr(2), new("-3 cups")},
		// A glued vulgar fraction is not a number in the spec, so "1½" is 1
		// followed by unit text, inside a range as anywhere else.
		{"1-1½ cups", 1, fptr(1), new("½ cups")},
		// Not ranges.
		{"-3 g", -3, nil, new("g")},
		{"6 - 7 g", 6, nil, new("- 7 g")},
		{"6–7 g", 6, nil, new("–7 g")},
		{"6- 7 g", 6, nil, new("- 7 g")},
		{"6 -7 g", 6, nil, new("-7 g")},
		{"2-x", 2, nil, new("-x")},
	}
	p := NewParser(WithRanges())
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := p.ParseAmountString(tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := Amount{Factor: tt.factor, Max: tt.max, Unit: tt.unit}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %s, want %s", fmtAmount(got), fmtAmount(want))
			}

			// Without the option the result matches the package-level
			// function, and is never a range.
			off, offErr := NewParser().ParseAmountString(tt.input)
			pkg, pkgErr := ParseAmountString(tt.input)
			if !reflect.DeepEqual(off, pkg) || (offErr == nil) != (pkgErr == nil) {
				t.Errorf("options off: got %s, package func gives %s", fmtAmount(off), fmtAmount(pkg))
			}
			if off.Max != nil {
				t.Errorf("options off: Max = %v, want nil", *off.Max)
			}
		})
	}
}

func TestRangesOffCompatibility(t *testing.T) {
	got, err := ParseAmountString("1-2 cups, 125-250 g")
	if err != nil {
		t.Fatal(err)
	}
	want := Amount{Factor: 1, Unit: new("-2 cups, 125-250 g")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %s, want %s", fmtAmount(got), fmtAmount(want))
	}
}

func TestIngredientExtensions(t *testing.T) {
	both := []Option{WithRanges(), WithIngredientAmountLists()}
	tests := []struct {
		name string
		opts []Option
		line string
		amt  *Amount
		alts []Amount
	}{
		{
			name: "list",
			opts: both,
			line: "*1 cup, 125 g* flour",
			amt:  &Amount{Factor: 1, Unit: new("cup")},
			alts: []Amount{{Factor: 125, Unit: new("g")}},
		},
		{
			name: "list of three",
			opts: both,
			line: "*1 cup, 125 g, 4.4 oz* flour",
			amt:  &Amount{Factor: 1, Unit: new("cup")},
			alts: []Amount{{Factor: 125, Unit: new("g")}, {Factor: 4.4, Unit: new("oz")}},
		},
		{
			name: "decimal comma is not split",
			opts: both,
			line: "*1,5 cups* milk",
			amt:  &Amount{Factor: 1.5, Unit: new("cups")},
		},
		{
			name: "decimal comma inside a list",
			opts: both,
			line: "*1,5 cups, 350 ml* milk",
			amt:  &Amount{Factor: 1.5, Unit: new("cups")},
			alts: []Amount{{Factor: 350, Unit: new("ml")}},
		},
		{
			name: "both extensions",
			opts: both,
			line: "*1-2 cups, 125-250 g* flour",
			amt:  &Amount{Factor: 1, Max: fptr(2), Unit: new("cups")},
			alts: []Amount{{Factor: 125, Max: fptr(250), Unit: new("g")}},
		},
		{
			name: "lists only",
			opts: []Option{WithIngredientAmountLists()},
			line: "*1-2 cups, 125-250 g* flour",
			amt:  &Amount{Factor: 1, Unit: new("-2 cups")},
			alts: []Amount{{Factor: 125, Unit: new("-250 g")}},
		},
		{
			name: "ranges only",
			opts: []Option{WithRanges()},
			line: "*1-2 cups, 125-250 g* flour",
			amt:  &Amount{Factor: 1, Max: fptr(2), Unit: new("cups, 125-250 g")},
		},
		{
			name: "options off",
			line: "*1-2 cups, 125-250 g* flour",
			amt:  &Amount{Factor: 1, Unit: new("-2 cups, 125-250 g")},
		},
		{
			name: "options off, list",
			line: "*1 cup, 125 g* flour",
			amt:  &Amount{Factor: 1, Unit: new("cup, 125 g")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := mustParse(t, "# T\n\n---\n\n- "+tt.line+"\n", tt.opts...)
			want := Ingredient{Name: strings.SplitN(tt.line, "* ", 2)[1], Amount: tt.amt, AltAmounts: tt.alts}
			if got := r.Ingredients[0]; !reflect.DeepEqual(got, want) {
				t.Errorf("got %s, want %s", fmtIngredient(got), fmtIngredient(want))
			}
		})
	}
}

func TestIngredientAmountListError(t *testing.T) {
	_, err := NewParser(WithIngredientAmountLists()).Parse(strings.NewReader("# T\n\n---\n\n- *1 cup, about* flour\n"))
	if err == nil || !strings.Contains(err.Error(), "unit without value") {
		t.Errorf("got error %v, want unit without value", err)
	}
}

func TestYieldRanges(t *testing.T) {
	src := "# T\n\n**4-6 servings, 1 loaf**\n\n---\n\n- salt\n"
	r := mustParse(t, src, WithRanges())
	want := []Amount{{Factor: 4, Max: fptr(6), Unit: new("servings")}, {Factor: 1, Unit: new("loaf")}}
	if !reflect.DeepEqual(r.Yields, want) {
		t.Errorf("got %v, want %v", fmtAmounts(r.Yields), fmtAmounts(want))
	}

	off := mustParse(t, src)
	wantOff := []Amount{{Factor: 4, Unit: new("-6 servings")}, {Factor: 1, Unit: new("loaf")}}
	if !reflect.DeepEqual(off.Yields, wantOff) {
		t.Errorf("options off: got %v, want %v", fmtAmounts(off.Yields), fmtAmounts(wantOff))
	}
}

const extensionsRecipe = `# Pancakes

**4-6 servings**

---

- *1-2 cups, 125-250 g* flour
- *1,5 cups* milk
- *1 cup, 125 g* sugar
- *½-1* eggs

## Topping

- *1/2-3/4 tsp* cinnamon
- salt
`

func TestExtensionsScale(t *testing.T) {
	r := mustParse(t, extensionsRecipe, WithRanges(), WithIngredientAmountLists())
	r.Scale(2)

	if got, want := r.Yields[0], (Amount{Factor: 8, Max: fptr(12), Unit: new("servings")}); !reflect.DeepEqual(got, want) {
		t.Errorf("yield: got %s, want %s", fmtAmount(got), fmtAmount(want))
	}
	wantIngs := []string{"2-4 cups, 250-500 g flour", "3 cups milk", "2 cup, 250 g sugar", "1-2 eggs"}
	for i, want := range wantIngs {
		if got := r.Ingredients[i].Serialize(2); got != want {
			t.Errorf("ingredient %d: got %q, want %q", i, got, want)
		}
	}
	if got, want := r.IngredientGroups[0].Ingredients[0].Serialize(2), "1-1.5 tsp cinnamon"; got != want {
		t.Errorf("group ingredient: got %q, want %q", got, want)
	}
}

func TestExtensionsScaleForYield(t *testing.T) {
	r := mustParse(t, extensionsRecipe, WithRanges(), WithIngredientAmountLists())
	target, err := NewParser(WithRanges()).ParseAmountString("12 servings")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.ScaleForYield(target); err != nil {
		t.Fatal(err)
	}
	// Factor 3, from the lower bound of 4-6 servings.
	if got, want := r.Yields[0].Serialize(2), "12-18 servings"; got != want {
		t.Errorf("yield: got %q, want %q", got, want)
	}
	if got, want := r.Ingredients[0].Serialize(2), "3-6 cups, 375-750 g flour"; got != want {
		t.Errorf("ingredient: got %q, want %q", got, want)
	}
}

func TestScaleForYieldRejectsRangeTarget(t *testing.T) {
	r := mustParse(t, extensionsRecipe, WithRanges())
	before := r.Clone()
	err := r.ScaleForYield(Amount{Factor: 6, Max: fptr(8), Unit: new("servings")})
	if err == nil {
		t.Fatal("expected an error for a ranged target")
	}
	if !reflect.DeepEqual(r, before) {
		t.Error("recipe changed despite the error")
	}
}

func TestExtensionsCloneIsDeep(t *testing.T) {
	r := mustParse(t, extensionsRecipe, WithRanges(), WithIngredientAmountLists())
	c := r.Clone()
	c.Scale(10)
	if got := r.Ingredients[0].Serialize(2); got != "1-2 cups, 125-250 g flour" {
		t.Errorf("original changed after scaling the clone: %q", got)
	}
}

func TestExtensionsMarkdownRoundTrip(t *testing.T) {
	opts := []Option{WithRanges(), WithIngredientAmountLists()}
	first := mustParse(t, extensionsRecipe, opts...)
	md := first.RenderMarkdown(2)
	for _, want := range []string{"**4-6 servings**", "- *1-2 cups, 125-250 g* flour", "- *1.5 cups* milk", "- *0.5-1* eggs"} {
		if !strings.Contains(md, want) {
			t.Errorf("rendered markdown missing %q:\n%s", want, md)
		}
	}
	second := mustParse(t, md, opts...)
	if !reflect.DeepEqual(first, second) {
		t.Errorf("round trip changed the recipe:\nfirst:  %+v\nsecond: %+v\nmarkdown:\n%s", first, second, md)
	}
}

func TestExtensionsJSON(t *testing.T) {
	r := mustParse(t, extensionsRecipe, WithRanges(), WithIngredientAmountLists())
	data, err := r.RenderJSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"yields":[{"factor":"4","unit":"servings","max":"6"}]`,
		`"amount":{"factor":"1","unit":"cups","max":"2"},"alt_amounts":[{"factor":"125","unit":"g","max":"250"}]`,
		`"amount":{"factor":"1.5","unit":"cups"},"link":null`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("JSON missing %s:\n%s", want, data)
		}
	}

	off := mustParse(t, extensionsRecipe)
	data, err = off.RenderJSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{`"max"`, `"alt_amounts"`} {
		if strings.Contains(string(data), unwanted) {
			t.Errorf("JSON with options off contains %s:\n%s", unwanted, data)
		}
	}
}

func TestExtensionsHTML(t *testing.T) {
	r := mustParse(t, extensionsRecipe, WithRanges(), WithIngredientAmountLists())
	html := r.RenderHTML(2)
	for _, want := range []string{
		`<strong>4–6 servings</strong>`,
		`<em class="recipemd-amount">1–2 cups</em><span class="recipemd-amount-alts">, <em class="recipemd-amount recipemd-amount-alt">125–250 g</em></span> <span class="recipemd-ingredient-name">flour</span>`,
		`<em class="recipemd-amount">1.5 cups</em> <span class="recipemd-ingredient-name">milk</span>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML missing %s:\n%s", want, html)
		}
	}
}

func mustParse(t *testing.T, src string, opts ...Option) *Recipe {
	t.Helper()
	r, err := NewParser(opts...).Parse(strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return r
}

func fmtAmount(a Amount) string {
	s := "{Factor:" + formatNumber(a.Factor, -1)
	if a.Max != nil {
		s += " Max:" + formatNumber(*a.Max, -1)
	}
	if a.Unit != nil {
		s += " Unit:" + *a.Unit
	}
	return s + "}"
}

func fmtAmounts(as []Amount) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = fmtAmount(a)
	}
	return out
}

func fmtIngredient(i Ingredient) string {
	s := "{Name:" + i.Name
	if i.Amount != nil {
		s += " Amount:" + fmtAmount(*i.Amount)
	}
	if i.AltAmounts != nil {
		s += " Alts:" + strings.Join(fmtAmounts(i.AltAmounts), ",")
	}
	return s + "}"
}
