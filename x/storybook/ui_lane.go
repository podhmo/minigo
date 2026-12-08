package storybook

// lane is one collapsible book section in a multi-book index. A
// single-book index uses one anonymous lane so the flat list keeps its
// existing appearance while both modes share the same template shape.
type lane struct {
	Key    string
	Name   string
	Count  int
	Hidden bool
	Groups []group
}

func lanesFromGroups(groups []group) []lane {
	var lanes []lane
	byKey := map[string]int{}
	for _, g := range groups {
		key := g.Book
		i, ok := byKey[key]
		if !ok {
			lanes = append(lanes, lane{Key: key, Name: key})
			i = len(lanes) - 1
			byKey[key] = i
		}
		lanes[i].Groups = append(lanes[i].Groups, g)
		lanes[i].Count += len(g.Entries)
	}
	for i := range lanes {
		lanes[i].Hidden = true
		for _, g := range lanes[i].Groups {
			if !g.Hidden {
				lanes[i].Hidden = false
				break
			}
		}
	}
	return lanes
}
