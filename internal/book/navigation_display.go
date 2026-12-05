package book

import "github.com/madamgy/recipie/internal/bookdocx"

// Navigation uses the renderer's projection with vacant source slots retained.
func navigationDisplayDocument(content bookdocx.ReaderDocument, options ...ReaderOptions) (bookdocx.ReaderDocument, error) {
	var context ReaderOptions
	if len(options) > 0 {
		context = options[0]
	}
	labels, err := newParentLabels(context)
	if err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	display, err := projectReaderNotices(content, labels)
	if err != nil {
		return bookdocx.ReaderDocument{}, err
	}
	for i, node := range content.Nodes {
		if node.Module == nil {
			continue
		}
		module := display.Nodes[i].Module
		visible := module.Content.Blocks
		module.Content.Blocks = make([]bookdocx.Block, len(node.Module.Content.Blocks))
		next := 0
		for index, block := range node.Module.Content.Blocks {
			if !block.DisplayOmitted() {
				module.Content.Blocks[index] = visible[next]
				next++
			}
		}
	}
	return projectRecipeLists(display), nil
}
