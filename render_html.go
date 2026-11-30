package recipemd

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"sync"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// RenderOption is a functional option for configuring HTML rendering.
// Options are passed to [Recipe.RenderHTML].
type RenderOption func(*renderConfig)

// WithGFMRendering returns a [RenderOption] that enables GitHub Flavored
// Markdown (GFM) extensions when converting the raw markdown held in the
// Description and Instructions fields to HTML.
//
// Pass it when the recipe was parsed by a [Parser] created with
// [WithGithubFormattedMarkdown], so that GFM constructs such as tables and
// strikethrough survive the round trip to HTML.
func WithGFMRendering() RenderOption {
	return func(c *renderConfig) {
		c.goldmarkExtensions = append(c.goldmarkExtensions, extension.GFM)
	}
}

type renderConfig struct {
	goldmarkExtensions []goldmark.Extender
}

// defaultHTMLProcessor is the plain CommonMark processor used when
// [Recipe.RenderHTML] is called without options. A single instance is shared
// across calls: goldmark builds a fresh parse context per Convert and guards
// its lazy renderer initialisation internally.
var defaultHTMLProcessor = sync.OnceValue(func() goldmark.Markdown { return goldmark.New() })

// processor returns the markdown processor described by the config.
func (c *renderConfig) processor() goldmark.Markdown {
	if len(c.goldmarkExtensions) == 0 {
		return defaultHTMLProcessor()
	}
	return goldmark.New(goldmark.WithExtensions(c.goldmarkExtensions...))
}

type htmlGroupCtx struct {
	IngredientGroup
	Level int
}

func (g htmlGroupCtx) Subgroups() []htmlGroupCtx {
	out := make([]htmlGroupCtx, len(g.IngredientGroups))
	for i, sg := range g.IngredientGroups {
		out[i] = htmlGroupCtx{sg, g.Level + 1}
	}
	return out
}

const htmlMainTmpl = `<article class="recipemd-recipe">
<h1 class="recipemd-title">{{ .Title }}</h1>
{{- if or (deref .Description) .Tags .Yields }}
<div class="recipemd-preamble">
  {{- with deref .Description }}
  <div class="recipemd-description">{{ renderMD . }}</div>
  {{- end }}
  {{- if .Tags }}
  <p class="recipemd-tags"><em>{{ join .Tags ", " }}</em></p>
  {{- end }}
  {{- if .Yields }}
  <p class="recipemd-yields"><strong>{{ serializeYields .Yields }}</strong></p>
  {{- end }}
</div>
{{- end }}
<hr class="recipemd-separator">
<section class="recipemd-ingredients">
{{ template "ingredients" .Ingredients -}}
{{ template "groups" (topGroups .IngredientGroups) -}}
</section>
{{- with deref .Instructions }}
<hr class="recipemd-separator">
<section class="recipemd-instructions">{{ renderMD . }}</section>
{{- end }}
</article>`

const htmlIngredientsTmpl = `{{ if . -}}
<ul class="recipemd-ingredient-list">
{{ range . -}}
  <li class="recipemd-ingredient">
    {{- if .Amount }}<em class="recipemd-amount">{{ serializeAmount .Amount }}</em>
      {{- with .AltAmounts }}<span class="recipemd-amount-alts">
        {{- range . }}, <em class="recipemd-amount recipemd-amount-alt">{{ serializeAmount . }}</em>{{ end -}}
      </span>{{ end }} {{ end -}}
    {{- if .Link }}<a class="recipemd-ingredient-link" href="{{ deref .Link }}">{{ .Name }}</a>
    {{- else }}<span class="recipemd-ingredient-name">{{ .Name }}</span>{{ end }}
  </li>
{{ end -}}
</ul>
{{ end }}`

const htmlGroupsTmpl = `{{ range . -}}
<div class="recipemd-ingredient-group">
{{ heading .Level .Title }}
{{ template "ingredients" .Ingredients -}}
{{ template "groups" .Subgroups }}
</div>
{{ end }}`

// RenderHTML renders the recipe as an HTML <article> element.
//
// RenderHTML is a simple reference renderer with deliberately plain markup.
// If you need different markup, write your own renderer over the exported
// [Recipe] fields; see the "Custom renderers" section of the package
// documentation.
//
// Numeric amounts are rounded to rounding decimal places (trailing zeros are
// removed); pass a negative value to use full float64 precision.
//
// The Description and Instructions fields, which are stored as raw markdown
// strings, are converted to HTML with a plain CommonMark processor unless
// [WithGFMRendering] is supplied. Ingredient amounts are wrapped in <em> and
// yields in <strong>, mirroring the emphasis encoding used in RecipeMD source.
// Range amounts (see [WithRanges]) are shown with an en dash ("1–2 cups").
// Alternative amounts (see [WithIngredientAmountLists]) follow the primary
// amount inside <span class="recipemd-amount-alts">, each in an <em> with the
// classes "recipemd-amount recipemd-amount-alt", so CSS can style or hide
// them; the span is omitted when there are none.
// All elements carry CSS class attributes with the prefix "recipemd-" for
// styling.
//
// Ingredient groups are rendered as nested <div> blocks; the heading level
// starts at h2 for top-level groups and increments for each sub-level.
//
// WARNING: This method is a work-in-progress and not yet ready for production
// use. Known limitations:
//   - Ingredient links reference raw .md file paths without any resolution or
//     conversion to HTML-friendly URLs.
//   - CommonMark reference-style links (e.g. [text][ref] with a separate
//     [ref]: url definition) only resolve correctly when the definition appears
//     in the same section (Description or Instructions) as the usage. Definitions
//     in one section are not visible when rendering the other, so cross-section
//     reflinks are silently left unresolved.
func (r *Recipe) RenderHTML(rounding int, opts ...RenderOption) string {
	cfg := &renderConfig{}
	for _, o := range opts {
		o(cfg)
	}

	return r.renderHTML(cfg.processor(), rounding)
}

// renderHTML renders the recipe using an explicit markdown processor for the
// Description and Instructions fields. It backs both [Recipe.RenderHTML] and
// the deprecated [Parser.RenderHTML], which supplies the parser's own
// processor so that its configuration carries over.
func (r *Recipe) renderHTML(md goldmark.Markdown, rounding int) string {
	funcs := htmlFuncMap(md, rounding)
	funcs["topGroups"] = func(groups []IngredientGroup) []htmlGroupCtx {
		out := make([]htmlGroupCtx, len(groups))
		for i, g := range groups {
			out[i] = htmlGroupCtx{g, 2}
		}
		return out
	}

	tmpl := template.Must(template.New("recipemd").Funcs(funcs).Parse(htmlMainTmpl))
	template.Must(tmpl.New("ingredients").Parse(htmlIngredientsTmpl))
	template.Must(tmpl.New("groups").Parse(htmlGroupsTmpl))

	var buf bytes.Buffer
	_ = tmpl.Execute(&buf, r)
	return buf.String()
}

func htmlFuncMap(md goldmark.Markdown, rounding int) template.FuncMap {
	return template.FuncMap{
		"join": strings.Join,
		"deref": func(s *string) string {
			if s == nil {
				return ""
			}
			return *s
		},
		// Ranges are shown with an en dash, the typographic range mark; the
		// HTML is not meant to be parsed back.
		"serializeAmount": func(a any) string {
			switch a := a.(type) {
			case *Amount:
				if a == nil {
					return ""
				}
				return a.serialize(rounding, "–")
			case Amount:
				return a.serialize(rounding, "–")
			}
			return ""
		},
		"serializeYields": func(yields []Amount) string {
			s := make([]string, len(yields))
			for i, y := range yields {
				s[i] = y.serialize(rounding, "–")
			}
			return strings.Join(s, ", ")
		},
		"renderMD": func(src string) template.HTML {
			var buf bytes.Buffer
			_ = md.Convert([]byte(src), &buf)
			return template.HTML(buf.String())
		},
		"heading": func(level int, title string) template.HTML {
			escaped := template.HTMLEscapeString(title)
			return template.HTML(fmt.Sprintf(`<h%d class="recipemd-group-title">%s</h%d>`, level, escaped, level))
		},
	}
}
