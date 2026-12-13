//go:build story

package experimental

import (
	"fmt"

	"github.com/podhmo/minigo/examples/storybook/experimentalhost"
)

func RenderUserCard(name, role string) {
	fmt.Print(experimentalhost.RenderUserCard(name, role))
}

// StoryExperimentalUserCard renders the migrated-style user card.
//
//storybook:category components
//storybook:gallery
//storybook:rendergroup RenderUserCard
func StoryExperimentalUserCard() {
	RenderUserCard("Ada Lovelace", "experimental renderer")
}

// StoryExperimentalUserCardLong renders the same component with long text.
//
//storybook:category components
//storybook:rendergroup RenderUserCard
func StoryExperimentalUserCardLong() {
	RenderUserCard("Ada Lovelace with a very long display name", "experimental renderer with a long role description")
}
