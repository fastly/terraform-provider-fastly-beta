package ngwafsignal

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fastly/go-fastly/v19/fastly/ngwaf/v1/scope"
	"github.com/fastly/go-fastly/v19/fastly/ngwaf/v1/signals"
)

func FlattenToModel(_ context.Context, signal *signals.Signal) (Model, error) {
	if signal == nil {
		return Model{}, fmt.Errorf("cannot flatten nil NGWAF signal")
	}
	if signal.SignalID == "" {
		return Model{}, fmt.Errorf("invalid NGWAF signal: id is missing")
	}
	if signal.Scope.Type == "" {
		return Model{}, fmt.Errorf("invalid NGWAF signal scope: type is missing")
	}
	if scope.Type(signal.Scope.Type) != scope.ScopeTypeAccount {
		return Model{}, fmt.Errorf("expected account-scoped NGWAF signal, got scope type %q", signal.Scope.Type)
	}

	return Model{
		ID:          types.StringValue(signal.SignalID),
		Name:        types.StringValue(signal.Name),
		Description: types.StringValue(signal.Description),
		ReferenceID: types.StringValue(signal.ReferenceID),
	}, nil
}
