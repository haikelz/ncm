package focus

import "context"

func Check(context.Context) (State, []App) {
	return Unsupported, nil
}

func Watch(context.Context, func(app string)) error {
	return ErrNotReady
}

func Install(context.Context) error {
	return ErrNotReady
}
