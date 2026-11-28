package local

import (
	"context"
	"encoding/json"
	"net/http"

	"google.golang.org/grpc"

	weftapi "github.com/w3ft-net/weft/api"
	"github.com/w3ft-net/weft/identity"
	"github.com/w3ft-net/weft/identity/open"
)

// GuestUser is who everyone is under WEFT_AUTH=guest.
const GuestUser = "guest"

// guest is an identity with no credential: every caller is the one guest. It is
// for a demo on a machine nobody else reaches, and is chosen only by naming it.
type guest struct{}

var _ weftapi.Identity = guest{}

func (guest) caller() identity.Caller { return guestCaller{} }

func (g guest) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		weftapi.RecordAccessIdentity(r, GuestUser)
		next.ServeHTTP(w, r.WithContext(identity.WithCaller(r.Context(), g.caller())))
	})
}

func (guest) Protect(next http.Handler) http.Handler          { return next }
func (guest) Entitled(context.Context, weftapi.Session) error { return nil }
func (guest) Forward(*http.Request) map[string]string         { return nil }
func (guest) Routes(rt *weftapi.Routes) {
	rt.Authed("GET /api/auth/me", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"id": GuestUser, "email": GuestUser, "session": "open"})
	}))
}

type guestCaller struct{}

func (guestCaller) Principal() identity.Principal { return open.Principal{User: GuestUser} }
func (guestCaller) UserID() string                { return GuestUser }

// guestServer is the coordinator's half: every call is the guest's.
type guestServer struct{}

func (guestServer) Interceptors(skip identity.SkipMethods) ([]grpc.UnaryServerInterceptor, []grpc.StreamServerInterceptor) {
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
