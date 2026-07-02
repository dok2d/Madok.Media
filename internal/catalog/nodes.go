package catalog

// Unified presentation model. A section, a container or a home row all present
// the same thing: a list of MediaNodes. A node is either a "group" (something
// you drill into — a video container or an audio folder) or a "leaf" (something
// you play/open — an audio track or a video item). This lets one frontend
// component render any section regardless of domain; the only domain-specific
// seam is what happens on a leaf click (audio → queue, video → open page),
// which the client derives from node.media/target.

// MediaNode is one cell in a unified view.
type MediaNode struct {
	Kind     string   `json:"kind"`         // "group" | "leaf"
	ID       string   `json:"id,omitempty"` // entity id (container/item/track)
	Title    string   `json:"title"`
	Subtitle string   `json:"subtitle,omitempty"`
	Cover    string   `json:"cover,omitempty"` // cover-store id (album/container/item)
	Year     *int     `json:"year,omitempty"`
	Count    int      `json:"count,omitempty"`    // group child count (subtitle nicety)
	Target   string   `json:"target,omitempty"`   // "container" | "item" | "section" — drill/open target type
	Media    string   `json:"media,omitempty"`    // leaf: "audio" | "video"
	Track    *Track   `json:"track,omitempty"`    // audio leaf: full payload for the play queue
	Children *NodeSet `json:"children,omitempty"` // audio group: inlined folder contents
	// SectionID is set on "section"-target groups (home previews of
	// folder-grouped music sections): the card links into that section.
	SectionID string `json:"section_id,omitempty"`
}

// NodeSet is a level of content: drill-in groups plus direct leaves.
type NodeSet struct {
	Groups []MediaNode `json:"groups"`
	Leaves []MediaNode `json:"leaves"`
}

// SectionContent is the unified response for getSection and getContainer.
type SectionContent struct {
	Section    *Section         `json:"section,omitempty"`
	Container  *VideoContainer  `json:"container,omitempty"`
	Title      string           `json:"title"`
	Display    string           `json:"display"`
	Breadcrumb []VideoContainer `json:"breadcrumb,omitempty"`
	Groups     []MediaNode      `json:"groups"`
	Leaves     []MediaNode      `json:"leaves"`
	// Resume: the user's "continue watching" pointer within this container's
	// subtree (series page → last episode + timecode, or the NEXT episode when
	// the last one was finished).
	Resume *ResumeInfo `json:"resume,omitempty"`
}

// ResumeInfo describes where to continue watching inside a container.
type ResumeInfo struct {
	ItemID   string   `json:"item_id"`
	Title    string   `json:"title"`
	Season   string   `json:"season,omitempty"` // owning sub-container (e.g. season), "" at root
	Position float64  `json:"position_seconds"` // 0 → start the episode from the beginning
	Duration *float64 `json:"duration_seconds,omitempty"`
}

// HomeBlock is one preview row on a domain home page: a section and a capped,
// flattened list of its nodes.
type HomeBlock struct {
	Section Section     `json:"section"`
	Nodes   []MediaNode `json:"nodes"`
}

// ── Node builders ──────────────────────────────────────────────────

func containerNode(c VideoContainer, count int) MediaNode {
	cover := c.ID
	if c.CoverID != nil && *c.CoverID != "" {
		cover = *c.CoverID
	}
	return MediaNode{Kind: "group", ID: c.ID, Title: c.Title, Cover: cover, Target: "container", Count: count}
}

func containerNodes(cs []VideoContainer) []MediaNode {
	out := make([]MediaNode, 0, len(cs))
	for _, c := range cs {
		out = append(out, containerNode(c, 0))
	}
	return out
}

func itemNode(it VideoItem) MediaNode {
	return MediaNode{Kind: "leaf", ID: it.ID, Title: it.Title, Cover: it.ID, Year: it.Year, Media: "video", Target: "item"}
}

func itemNodes(items []VideoItem) []MediaNode {
	out := make([]MediaNode, 0, len(items))
	for _, it := range items {
		out = append(out, itemNode(it))
	}
	return out
}

func trackNode(t Track) MediaNode {
	var cover, sub string
	if t.AlbumID != nil {
		cover = *t.AlbumID
	}
	if t.ArtistName != nil {
		sub = *t.ArtistName
	}
	tt := t // copy so &tt is stable per node
	return MediaNode{Kind: "leaf", ID: t.ID, Title: t.Title, Subtitle: sub, Cover: cover, Year: t.Year, Media: "audio", Track: &tt}
}

func trackNodes(tracks []Track) []MediaNode {
	out := make([]MediaNode, 0, len(tracks))
	for _, t := range tracks {
		out = append(out, trackNode(t))
	}
	return out
}
