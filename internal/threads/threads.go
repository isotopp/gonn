// Package threads sorts the articles of a group into threads, by their
// references and base subjects, as the REFERENCES algorithm of RFC 5256
// section 3 does. It knows nothing about users, storage or HTTP.
//
// All it reads was written by strangers, so it works in close to linear
// time and without recursion, whatever the headers say.
package threads

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// Limits for message IDs in headers. maxIDLength is that of RFC 5536.
// Of a longer list of references, the first and the last ones are used: the
// same that RFC 5537 section 3.4.4 wants kept when a list is shortened. The
// articles left out still have their place from their own references, and
// 30 bounds the time and memory that 5,000 hostile lists can take.
const (
	maxIDLength   = 250
	maxReferences = 30
)

// Article is what Build needs to know of an article.
type Article struct {
	// Number identifies the article. No two given articles share one.
	Number    int64
	MessageID string
	// References and InReplyTo are the values of these headers, or empty.
	// InReplyTo counts only if References has no usable message ID.
	References string
	InReplyTo  string
	// Subject is decoded.
	Subject string
	// Date is when the article was sent. Without a usable Date header it
	// should be the time of arrival.
	Date time.Time
	// Context marks an article that is there to show the thread, such as
	// one that was read. It does not count for the order of the threads.
	Context bool
}

// Thread is a thread with at least one article.
type Thread struct {
	// Subject is the base subject of the first article. It can be empty.
	Subject string
	// Root is the message ID of the article that the thread started with,
	// as far as the references tell, whether it was given or not. It is
	// empty if that article was given without a valid message ID.
	Root string
	// Joined are the roots of further threads that are part of this one
	// because they have the same subject.
	Joined []string
	// Articles are in reading order: each before its replies, and replies
	// to the same article by date.
	Articles []Entry
}

// Entry is the place of an article in its thread.
type Entry struct {
	Number int64
	// Depth is the number of given articles above this one. So the first
	// article has depth 0, and so have others if the article that they
	// answer is missing.
	Depth int
}

// none stands for no node.
const none = -1

// forest links the articles and the missing ones that references name. Its
// nodes are the articles by date, then the missing ones.
type forest struct {
	articles []Article
	ids      []string // By node; only valid message IDs.
	byID     map[string]int
	parent   []int
	// up leads from a node towards the top of its tree, in fewer steps
	// than parent. A top leads to itself.
	up []int
}

// Build sorts articles into threads. The threads are in the order of their
// oldest article that is not Context; those of only Context articles come
// last. The order of the input does not matter.
func Build(articles []Article) []Thread {
	f := newForest(articles)
	f.linkReferences()
	above := f.givenParents()
	groups := f.group(above)
	f.joinSubjects(above, groups)
	return f.threads(above, groups)
}

func newForest(articles []Article) *forest {
	f := &forest{
		// By date, and by number within a date. From here on, the order
		// of nodes is that of the RFC for siblings and threads.
		articles: slices.SortedFunc(slices.Values(articles), func(a, b Article) int {
			return cmp.Or(a.Date.Compare(b.Date), cmp.Compare(a.Number, b.Number))
		}),
		byID: make(map[string]int, 2*len(articles)),
	}
	for node, a := range f.articles {
		f.add("")
		if !validID(a.MessageID) {
			continue
		}
		f.ids[node] = a.MessageID
		// References to a repeated ID mean the lowest number.
		if first, found := f.byID[a.MessageID]; !found || a.Number < f.articles[first].Number {
			f.byID[a.MessageID] = node
		}
	}
	return f
}

// add makes a node without a parent.
func (f *forest) add(id string) int {
	node := len(f.parent)
	f.ids = append(f.ids, id)
	f.parent = append(f.parent, none)
	f.up = append(f.up, node)
	return node
}

// top returns the top of a node's tree.
func (f *forest) top(node int) int {
	for f.up[node] != node {
		f.up[node] = f.up[f.up[node]]
		node = f.up[node]
	}
	return node
}

// link makes parent the parent of child, unless child has one or is above
// parent already.
func (f *forest) link(parent, child int) {
	if f.parent[child] != none || f.top(parent) == child {
		return
	}
	f.parent[child] = parent
	f.up[child] = parent
}

// linkReferences is step 1 of the RFC. The RFC takes article by article and
// cuts a link made from another's references when it comes to the article
// itself. Here each article is first linked to the parent it names, and
// only then do the references of others fill the gaps. So no link is cut,
// and finding loops stays cheap.
func (f *forest) linkReferences() {
	byNumber := make([]int, len(f.articles))
	for node := range byNumber {
		byNumber[node] = node
	}
	slices.SortFunc(byNumber, func(a, b int) int {
		return cmp.Compare(f.articles[a].Number, f.articles[b].Number)
	})
	references := make([][]int, len(f.articles))
	var ids []string
	for _, node := range byNumber {
		ids = appendReferences(ids[:0], &f.articles[node])
		if len(ids) == 0 {
			continue
		}
		nodes := make([]int, len(ids))
		for i, id := range ids {
			known, found := f.byID[id]
			if !found {
				known = f.add(id)
				f.byID[id] = known
			}
			nodes[i] = known
		}
		references[node] = nodes
		f.link(nodes[len(nodes)-1], node)
	}
	for _, node := range byNumber {
		nodes := references[node]
		for i := 1; i < len(nodes); i++ {
			f.link(nodes[i-1], nodes[i])
		}
	}
}

// givenParents returns for each node the nearest article above it that was
// given, or none. This is step 3 of the RFC, which removes the missing ones.
func (f *forest) givenParents() []int {
	const unknown = -2
	above := make([]int, len(f.parent))
	for node := range above {
		above[node] = unknown
	}
	for node := range f.articles {
		// Up to an article or a missing one that is done, then the same
		// way again to note the result.
		end := f.parent[node]
		for end >= len(f.articles) && above[end] == unknown {
			end = f.parent[end]
		}
		found := end
		if end >= len(f.articles) {
			found = above[end]
		}
		above[node] = found
		for missing := f.parent[node]; missing != end; missing = f.parent[missing] {
			above[missing] = found
		}
	}
	return above
}

// group is a thread in the making: the articles of a tree that have none
// above them.
type group struct {
	// members are by date until groups are joined.
	members []int
	// single is set if the group is one article and what follows it. If
	// not, its members answer something that is missing.
	single bool
	// reply is set for a single article that is a reply or forward.
	reply bool
}

// group finds the groups, in the order of their first articles. This is
// step 4 of the RFC.
func (f *forest) group(above []int) []*group {
	var groups []*group
	byTop := make(map[int]*group)
	for node := range f.articles {
		if above[node] != none {
			continue
		}
		top := f.top(node)
		g := byTop[top]
		if g == nil {
			g = &group{}
			byTop[top] = g
			groups = append(groups, g)
		}
		g.members = append(g.members, node)
	}
	return groups
}

// joinSubjects joins the groups with the same base subject. This is step 5
// of the RFC. A group that was joined to another is left without members.
func (f *forest) joinSubjects(above []int, groups []*group) {
	// The group that the others of its subject join: one whose beginning
	// is missing, else one that starts with a new article, else the first.
	target := make(map[string]*group)
	keys := make([]string, len(groups))
	for i, g := range groups {
		base, reply := parseSubject(f.articles[g.members[0]].Subject)
		g.single = len(g.members) == 1
		g.reply = g.single && reply
		if keys[i] = foldCase(base); keys[i] == "" {
			continue
		}
		t := target[keys[i]]
		if t == nil || t.single && (!g.single || t.reply && !g.reply) {
			target[keys[i]] = g
		}
	}
	for i, g := range groups {
		t := target[keys[i]]
		if t == nil || t == g {
			continue
		}
		if t.single && g.reply && !t.reply {
			above[g.members[0]] = t.members[0]
		} else {
			t.members = append(t.members, g.members...)
			t.single = false
		}
		g.members = nil
	}
}

// threads writes down the groups in their order. This is step 6 of the RFC.
func (f *forest) threads(above []int, groups []*group) []Thread {
	// The first reply to each article and the next one to the same. Going
	// backwards leaves the replies in the order of nodes.
	n := len(f.articles)
	reply, next := make([]int, n), make([]int, n)
	for node := range n {
		reply[node] = none
	}
	for node := n - 1; node >= 0; node-- {
		next[node] = none
		if parent := above[node]; parent != none {
			next[node], reply[parent] = reply[parent], node
		}
	}

	type dated struct {
		oldest int // The first article that counts, or n.
		first  int
		thread Thread
	}
	var found []dated
	listed := make([]bool, len(f.parent)) // Tops whose roots are noted.
	for _, g := range groups {
		if len(g.members) == 0 {
			continue
		}
		slices.Sort(g.members)
		d := dated{oldest: n, first: g.members[0]}
		d.thread.Subject = BaseSubject(f.articles[d.first].Subject)
		d.thread.Root = f.ids[f.top(d.first)]
		visit := func(node, depth int) {
			a := &f.articles[node]
			d.thread.Articles = append(d.thread.Articles, Entry{Number: a.Number, Depth: depth})
			if !a.Context {
				d.oldest = min(d.oldest, node)
			}
			if top := f.top(node); !listed[top] {
				listed[top] = true
				if root := f.ids[top]; node != d.first && root != "" {
					d.thread.Joined = append(d.thread.Joined, root)
				}
			}
		}
		for _, member := range g.members {
			// Down to the first reply, else on to the next one, of the
			// article itself or of the nearest above that has one.
			for node, depth := member, 0; ; {
				visit(node, depth)
				if reply[node] != none {
					node = reply[node]
					depth++
					continue
				}
				for node != member && next[node] == none {
					node = above[node]
					depth--
				}
				if node == member {
					break
				}
				node = next[node]
			}
		}
		found = append(found, d)
	}
	slices.SortFunc(found, func(a, b dated) int {
		return cmp.Or(cmp.Compare(a.oldest, b.oldest), cmp.Compare(a.first, b.first))
	})
	built := make([]Thread, len(found))
	for i, d := range found {
		built[i] = d.thread
	}
	return built
}

// appendReferences appends the message IDs an article refers to, the parent
// last.
func appendReferences(ids []string, a *Article) []string {
	first, rest := nextID(a.References)
	if first == "" {
		// More than one ID here is not a list of ancestors.
		if first, _ = nextID(a.InReplyTo); first == "" {
			return ids
		}
		return append(ids, first)
	}
	// The others from the end, so that the middle of a very long list is
	// not read.
	start := len(ids)
	for len(ids)-start < maxReferences-1 {
		var id string
		if id, rest = lastID(rest); id == "" {
			break
		}
		ids = append(ids, id)
	}
	ids = append(ids, first)
	slices.Reverse(ids[start:])
	return ids
}

// Parent returns the message ID of the article that another one answers, from
// the values of its References and In-Reply-To headers, or an empty one. Build
// makes the same choice.
func Parent(references, inReplyTo string) string {
	if id, _ := lastID(references); id != "" {
		return id
	}
	id, _ := nextID(inReplyTo)
	return id
}

// nextID returns the first valid message ID in s and what follows it, or
// an empty ID if there is none.
func nextID(s string) (id, rest string) {
	for {
		open := strings.IndexByte(s, '<')
		if open < 0 {
			return "", ""
		}
		s = s[open:]
		end := strings.IndexAny(s[1:], "<>")
		if end < 0 {
			return "", ""
		}
		if s[1+end] == '<' {
			s = s[1+end:]
			continue
		}
		if id, s = s[:end+2], s[end+2:]; validID(id) {
			return id, s
		}
	}
}

// lastID returns the last valid message ID in s and what precedes it, or an
// empty ID if there is none.
func lastID(s string) (id, rest string) {
	for {
		end := strings.LastIndexByte(s, '>')
		if end < 0 {
			return "", ""
		}
		open := strings.LastIndexAny(s[:end], "<>")
		if open < 0 {
			return "", ""
		}
		if s[open] == '>' {
			s = s[:open+1]
			continue
		}
		if id, s = s[open:end+1], s[:open]; validID(id) {
			return id, s
		}
	}
}

// validID reports whether id can be the message ID of an article. It is
// less strict than RFC 5536: an ID that no article can have does no harm.
func validID(id string) bool {
	if len(id) > maxIDLength || len(id) < 2 || id[0] != '<' || id[len(id)-1] != '>' {
		return false
	}
	local, domain, found := strings.Cut(id[1:len(id)-1], "@")
	return found && local != "" && domain != "" && strings.IndexFunc(id, func(r rune) bool {
		return r <= ' ' || r > '~'
	}) < 0
}
