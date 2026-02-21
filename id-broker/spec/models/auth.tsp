using Http;

namespace IdBroker;

// ── Common ───────────────────────────────────────────────

model ErrorResponse {
  @statusCode statusCode: 400 | 401 | 404 | 500;
  error: string;
  message: string;
}

model HealthResponse {
  @statusCode statusCode: 200;
  status: "ok";
}

// ── Login ────────────────────────────────────────────────

model LoginRequest {
  email: string;
  login_challenge: string;
}

/** 認証方式の判定 */
enum AuthMethod {
  internal,
  external,
}

model LoginResponse {
  @statusCode statusCode: 200;
  auth_method: AuthMethod;

  /** internal の場合は null、external の場合はリダイレクト URL */
  redirect_url?: string;

  /** internal の場合にフロント側で利用 */
  login_challenge?: string;
}

// ── Password Login ───────────────────────────────────────

model PasswordLoginRequest {
  email: string;
  password: string;
  login_challenge: string;
}

model PasswordLoginResponse {
  @statusCode statusCode: 200;

  /** Hydra の redirect URL */
  redirect_url: string;
}

// ── Callback ─────────────────────────────────────────────

model CallbackResponse {
  @statusCode statusCode: 302;
  @header("Location") location: string;
}

// ── Consent ──────────────────────────────────────────────

model ConsentRequest {
  consent_challenge: string;
}

model ConsentResponse {
  @statusCode statusCode: 200;

  /** Hydra の redirect URL */
  redirect_url: string;
}
