package content

import "html/template"

// Body renders a Markdown body with the same pipeline and sanitizer as posts.
// The editor preview and the published page cannot drift apart this way.
func (r *Renderer) Body(body, lang string) (template.HTML, error) {
	return r.render([]byte(body), lang)
}

// Validate parses a post file and reports why a reader would see it skipped.
func (r *Renderer) Validate(key string, src []byte) error {
	_, err := r.Parse(key, src)
	return err
}
