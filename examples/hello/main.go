package main

import (
	"fmt"
	"os"

	"github.com/losinggeneration/rovel"
	"github.com/losinggeneration/rovel/ui"
	"github.com/losinggeneration/rovel/ui/layout"
	"github.com/losinggeneration/rovel/ui/widgets"
)

const ActionQuit ui.Action = iota + 100

var appOpts = rovel.AppOpts{
	ResolveAction: ui.NewResolver(quitKeymap{}),
}

type quitKeymap struct{}

func (quitKeymap) Resolve(_ ui.KeyContext, _ ui.Keystroke) (ui.Action, bool) {
	return ActionQuit, true
}

type Root struct {
	*layout.HStack
}

func (r *Root) HandleAction(act ui.Action, ctx *rovel.Ctx) bool {
	if act == ActionQuit {
		ctx.Quit()

		return true
	}

	return false
}

func main() {
	app, err := rovel.New(appOpts)
	if err != nil {
		panic(err)
	}

	border := layout.NewBorder(widgets.NewLabel("world"))
	border.SetTitle(nil, "hello")

	root := layout.NewHStack()
	root.AddChild(layout.AlignChild(border, layout.AlignCenter, layout.AlignCenter))

	app.SetRoot(&Root{root})

	if err := app.Enable(); err != nil {
		panic(err)
	}

	defer func() {
		err := app.Restore()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to restore terminal: %v\n", err)
		}
	}()

	if err := app.Run(); err != nil {
		panic(err)
	}
}
