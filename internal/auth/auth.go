package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/99designs/gqlgen/graphql"
	"github.com/ethereum/go-ethereum/common"
)

const (
	tokenIdArg = "tokenId"
)

type UnauthorizedError struct {
	message string
	err     error
}

func (e UnauthorizedError) Error() string {
	if e.message != "" {
		if e.err != nil {
			return fmt.Sprintf("unauthorized: %s: %s", e.message, e.err)
		}
		return fmt.Sprintf("unauthorized: %s", e.message)
	}
	if e.err != nil {
		return fmt.Sprintf("unauthorized: %s", e.err)
	}
	return "unauthorized"
}

func (e UnauthorizedError) Unwrap() error {
	return e.err
}

func newError(msg string, args ...any) error {
	return UnauthorizedError{message: fmt.Sprintf(msg, args...)}
}

// NewVehicleTokenCheck returns the @requiresVehicleToken directive: the token's asset must be
// the queried vehicle, on the vehicle contract requiredAddr on chain requiredChainID.
func NewVehicleTokenCheck(requiredAddr common.Address, requiredChainID uint64) func(context.Context, any, graphql.Resolver) (any, error) {
	return func(ctx context.Context, _ any, next graphql.Resolver) (any, error) {
		vehicleTokenID, err := getArg[int](ctx, tokenIdArg)
		if err != nil {
			return nil, UnauthorizedError{err: err}
		}

		if err := validateHeader(ctx, requiredAddr, requiredChainID, vehicleTokenID); err != nil {
			return nil, UnauthorizedError{err: err}
		}

		return next(ctx)
	}
}

func validateHeader(ctx context.Context, requiredAddr common.Address, requiredChainID uint64, tokenID int) error {
	claim, err := getTelemetryClaim(ctx)
	if err != nil {
		return err
	}

	if claim.AssetDID.ChainID != requiredChainID {
		return newError("chain in claim is %d instead of the required %d", claim.AssetDID.ChainID, requiredChainID)
	}

	if claim.AssetDID.ContractAddress != requiredAddr {
		return newError("contract in claim is %s instead of the required %s", claim.AssetDID.ContractAddress, requiredAddr)
	}

	if claim.AssetDID.TokenID.Int64() != int64(tokenID) {
		return newError("token id does not match")
	}

	return nil
}

// AllOfPrivilegeCheck checks if the claim set in the context includes the required privileges.
func AllOfPrivilegeCheck(ctx context.Context, _ any, next graphql.Resolver, requiredPrivs []string) (any, error) {
	claim, err := getTelemetryClaim(ctx)
	if err != nil {
		return nil, UnauthorizedError{err: err}
	}

	for _, priv := range requiredPrivs {
		if !slices.Contains(claim.Permissions, priv) {
			return nil, MissingPrivilegeError(priv)
		}
	}

	return next(ctx)
}

// OneOfPrivilegeCheck checks if the claim set in the context includes at least one of the required privileges.
func OneOfPrivilegeCheck(ctx context.Context, _ any, next graphql.Resolver, requiredPrivs []string) (any, error) {
	claim, err := getTelemetryClaim(ctx)
	if err != nil {
		return nil, UnauthorizedError{err: err}
	}

	for _, priv := range requiredPrivs {
		if slices.Contains(claim.Permissions, priv) {
			return next(ctx)
		}
	}

	return nil, newError("requires at least one of the following privileges %v", requiredPrivs)
}

func getArg[T any](ctx context.Context, name string) (T, error) {
	var resp T
	fCtx := graphql.GetFieldContext(ctx)
	if fCtx == nil {
		return resp, errors.New("no field context found")
	}

	val, ok := fCtx.Args[name]
	if !ok {
		return resp, fmt.Errorf("no argument named %s", name)
	}

	resp, ok = val.(T)
	if !ok {
		return resp, fmt.Errorf("argument %s had type %T instead of the expected %T", name, val, resp)
	}

	return resp, nil
}

// MissingPrivilegeError is the error a field gets when the token lacks priv.
func MissingPrivilegeError(priv string) error {
	return newError("missing required privilege(s) %s", priv)
}
