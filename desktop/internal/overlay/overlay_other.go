//go:build !windows

package overlay

import "encoding/json"

type Overlay struct{}

func New() *Overlay                                             { return &Overlay{} }
func (o *Overlay) ApplyDraw(string, map[string]json.RawMessage) {}
func (o *Overlay) DrawEvent(string)                             {}
func (o *Overlay) FlyTo(int, int)                               {}
func (o *Overlay) Close()                                       {}
