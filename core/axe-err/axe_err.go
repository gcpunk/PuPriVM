package axe_err

type Unimplement struct {
}

func (u *Unimplement) Error() string {
	return "unimplement"
}

type UnexpectedLanguage struct {
	GivenLanguage string
}

func (e *UnexpectedLanguage) Error() string {
	return "unexpected language" + e.GivenLanguage
}

type UnexpectedTargetVrf struct {
	GivenTargetVrf string
}

func (e *UnexpectedTargetVrf) Error() string {
	return "unexpected target verify" + e.GivenTargetVrf
}
