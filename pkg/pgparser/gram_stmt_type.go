package pgparser

// typeAttributes checks the attribute list of CREATE TYPE ... AS (...):
// '(' [ColId Typename [COLLATE any_name] [, ...]] ')'.
func (g *gram) typeAttributes() error {
	if err := g.expectSelf("("); err != nil {
		return err
	}
	if g.acceptSelf(")") {
		return nil
	}
	for {
		if _, err := g.colID(); err != nil {
			return err
		}
		if _, err := g.typeName(); err != nil {
			return err
		}
		if g.accept("collate") {
			if _, err := g.anyName(); err != nil {
				return err
			}
		}
		if !g.acceptSelf(",") {
			return g.expectSelf(")")
		}
	}
}

// definition checks a definition list, '(' def_elem [, ...] ')', where
// def_elem is ColLabel ['=' def_arg].
func (g *gram) definition() error {
	if err := g.expectSelf("("); err != nil {
		return err
	}
	for {
		if _, err := g.colLabel(); err != nil {
			return err
		}
		if g.acceptSelf("=") {
			if _, err := g.defArg(); err != nil {
				return err
			}
		}
		if !g.acceptSelf(",") {
			return g.expectSelf(")")
		}
	}
}
