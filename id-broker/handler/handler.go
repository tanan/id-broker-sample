package handler

import (
	"context"
	"errors"
	"log"

	api "github.com/tanan/id-broker-sample/id-broker/handler/generated"
	"github.com/tanan/id-broker-sample/id-broker/service"
)

// Handler は ogen の Handler インターフェースを実装する。
type Handler struct {
	userService    *service.UserService
	authService    *service.AuthService
	consentService *service.ConsentService
}

// NewHandler は新しい Handler を返す。
//
// Example:
//
//	h := handler.NewHandler(userService, authService, consentService)
//	srv, err := api.NewServer(h)
func NewHandler(userService *service.UserService, authService *service.AuthService, consentService *service.ConsentService) *Handler {
	return &Handler{
		userService:    userService,
		authService:    authService,
		consentService: consentService,
	}
}

// AdminInviteUser はユーザー招待 API を処理する。
//
// POST /admin/invite
func (h *Handler) AdminInviteUser(ctx context.Context, req *api.InviteUserRequest) (api.AdminInviteUserRes, error) {
	out, err := h.userService.InviteUser(ctx, service.InviteUserInput{
		Email: req.GetEmail(),
		Role:  req.GetRole(),
	})
	if err != nil {
		log.Printf("InviteUser error: %v", err)

		if errors.Is(err, service.ErrNotFound) {
			return &api.AdminInviteUserNotFound{
				Error:   "not_found",
				Message: "tenant not found for email domain",
			}, nil
		}

		return &api.AdminInviteUserInternalServerError{
			Error:   "internal_error",
			Message: err.Error(),
		}, nil
	}

	return &api.InviteUserResponse{
		UserID:   out.UserID,
		Email:    out.Email,
		TenantID: out.TenantID,
		Status:   api.InviteUserResponseStatusInvited,
	}, nil
}

// HealthCheck はヘルスチェック API を処理する。
//
// GET /health
func (h *Handler) HealthCheck(ctx context.Context) (*api.HealthResponse, error) {
	return &api.HealthResponse{
		Status: api.HealthResponseStatusOk,
	}, nil
}

// CallbackHandleCallback は External IdP コールバックを処理する。
//
// GET /callback?code=xxx&state=xxx
// 成功時は 302 リダイレクトで Hydra に戻す。
func (h *Handler) CallbackHandleCallback(ctx context.Context, params api.CallbackHandleCallbackParams) (api.CallbackHandleCallbackRes, error) {
	out, err := h.authService.HandleExternalCallback(ctx, service.HandleExternalCallbackInput{
		Code:  params.Code,
		State: params.State,
	})
	if err != nil {
		log.Printf("HandleExternalCallback error: %v", err)

		if errors.Is(err, service.ErrUnauthorized) {
			return &api.CallbackHandleCallbackBadRequest{
				Error:   "bad_request",
				Message: "invalid or expired state parameter",
			}, nil
		}

		if errors.Is(err, service.ErrNotFound) {
			return &api.CallbackHandleCallbackNotFound{
				Error:   "not_found",
				Message: "user not found for external identity",
			}, nil
		}

		return &api.CallbackHandleCallbackInternalServerError{
			Error:   "internal_error",
			Message: err.Error(),
		}, nil
	}

	return &api.CallbackHandleCallbackFound{
		Location: out.RedirectURL,
	}, nil
}

// ConsentHandleConsent は Hydra consent 処理を行う。
//
// POST /consent
func (h *Handler) ConsentHandleConsent(ctx context.Context, req *api.ConsentRequest) (api.ConsentHandleConsentRes, error) {
	out, err := h.consentService.HandleConsent(ctx, service.HandleConsentInput{
		ConsentChallenge: req.GetConsentChallenge(),
	})
	if err != nil {
		log.Printf("HandleConsent error: %v", err)

		if errors.Is(err, service.ErrNotFound) {
			return &api.ConsentHandleConsentNotFound{
				Error:   "not_found",
				Message: "user not found",
			}, nil
		}

		return &api.ConsentHandleConsentInternalServerError{
			Error:   "internal_error",
			Message: err.Error(),
		}, nil
	}

	return &api.ConsentResponse{
		RedirectURL: out.RedirectURL,
	}, nil
}

// LoginDetermineAuthMethod は認証方式の判定を行う。
//
// POST /login
func (h *Handler) LoginDetermineAuthMethod(ctx context.Context, req *api.LoginRequest) (api.LoginDetermineAuthMethodRes, error) {
	out, err := h.authService.DetermineAuthMethod(ctx, service.DetermineAuthMethodInput{
		Email:          req.GetEmail(),
		LoginChallenge: req.GetLoginChallenge(),
	})
	if err != nil {
		log.Printf("DetermineAuthMethod error: %v", err)

		if errors.Is(err, service.ErrNotFound) {
			return &api.LoginDetermineAuthMethodNotFound{
				Error:   "not_found",
				Message: "tenant not found for email domain",
			}, nil
		}

		return &api.LoginDetermineAuthMethodInternalServerError{
			Error:   "internal_error",
			Message: err.Error(),
		}, nil
	}

	// skip=true の場合は redirect_url のみ返す
	if out.AuthMethod == "" && out.RedirectURL != "" {
		return &api.LoginResponse{
			RedirectURL: api.NewOptString(out.RedirectURL),
		}, nil
	}

	resp := &api.LoginResponse{}
	switch out.AuthMethod {
	case service.AuthMethodInternal:
		resp.AuthMethod = api.AuthMethodInternal
		resp.LoginChallenge = api.NewOptString(out.LoginChallenge)
	case service.AuthMethodExternal:
		resp.AuthMethod = api.AuthMethodExternal
		resp.RedirectURL = api.NewOptString(out.RedirectURL)
	}

	return resp, nil
}

// PasswordLoginPasswordLogin は Kratos によるパスワード認証を行う。
//
// POST /password-login
func (h *Handler) PasswordLoginPasswordLogin(ctx context.Context, req *api.PasswordLoginRequest) (api.PasswordLoginPasswordLoginRes, error) {
	out, err := h.authService.PasswordLogin(ctx, service.PasswordLoginInput{
		Email:          req.GetEmail(),
		Password:       req.GetPassword(),
		LoginChallenge: req.GetLoginChallenge(),
	})
	if err != nil {
		log.Printf("PasswordLogin error: %v", err)

		if errors.Is(err, service.ErrUnauthorized) {
			return &api.PasswordLoginPasswordLoginUnauthorized{
				Error:   "unauthorized",
				Message: "invalid email or password",
			}, nil
		}

		if errors.Is(err, service.ErrNotFound) {
			return &api.PasswordLoginPasswordLoginNotFound{
				Error:   "not_found",
				Message: "user not found",
			}, nil
		}

		return &api.PasswordLoginPasswordLoginInternalServerError{
			Error:   "internal_error",
			Message: err.Error(),
		}, nil
	}

	return &api.PasswordLoginResponse{
		RedirectURL: out.RedirectURL,
	}, nil
}
