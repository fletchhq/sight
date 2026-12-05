// Package richtext renders, cleans, and measures rich text for Sight fields
// and public pages. One Renderer holds a field's configuration: storage mode
// (GFM Markdown or semantic HTML), enabled features, and the classes each
// element gets at display time.
//
// Content is stored without classes. Clean turns submitted HTML into the
// canonical classless form; Render sanitizes stored content again, runs
// app transforms, and adds the configured classes, so the admin preview and
// the public page render the same markup. The editor bundle reads the same
// configuration from ClientConfig.
//
// The package does not import github.com/fletchhq/sight; a public site can
// render content without linking the admin panel.
package richtext
