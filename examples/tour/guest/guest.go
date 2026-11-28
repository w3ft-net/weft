// Package guest is the identity of a stack with no sign-in: every caller is the
// one guest. It is for a machine nobody else reaches.
package guest

import (
	"context"
	"encoding/json"
	"net/http"

	"google.golang.org/grpc"

	weftapi "github.com/w3ft-net/weft/api"
	"github.com/w3ft-net/weft/identity"
	"github.com/w3ft-net/weft/identity/open"
)

// User is who everyone is.
const User = "guest"

// Identity is the api's half: an identity with no credential.
type Identity struct{}

var _ weftapi.Identity = Identity{}

func (Identity) caller() identity.Caller { return guestCaller{} }

func (g Identity) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		weftapi.RecordAccessIdentity(r, User)
		next.ServeHTTP(w, r.WithContext(identity.WithCaller(r.Context(), g.caller())))
	})
}

func (Identity) Protect(next http.Handler) http.Handler          { return next }
func (Identity) Entitled(context.Context, weftapi.Session) error { return nil }
func (Identity) Forward(*http.Request) map[string]string         { return nil }
func (Identity) Routes(rt *weftapi.Routes) {
	rt.Authed("GET /api/auth/me", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"id": User, "email": User, "session": "open"})
	}))
}

type guestCaller struct{}

func (guestCaller) Principal() identity.Principal { return open.Principal{User: User} }
func (guestCaller) UserID() string                { return User }

// Server is the coordinator's half: every call is the guest's.
type Server struct{}

func (Server) Interceptors(skip identity.SkipMethods) ([]grpc.UnaryServerInterceptor, []grpc.StreamServerInterceptor) {
	unary := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		if !skip[info.FullMethod] {
			ctx = identity.WithCaller(ctx, guestCaller{})
		}
		return h(ctx, req)
	}
	stream := func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, h grpc.StreamHandler) error {
		if skip[info.FullMethod] {
			return h(srv, ss)
		}
		return h(srv, &guestStream{ServerStream: ss, ctx: identity.WithCaller(ss.Context(), guestCaller{})})
	}
	return []grpc.UnaryServerInterceptor{unary}, []grpc.StreamServerInterceptor{stream}
}

type guestStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *guestStream) Context() context.Context { return s.ctx }
