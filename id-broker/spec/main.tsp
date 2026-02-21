import "@typespec/http";
import "@typespec/rest";
import "@typespec/openapi";
import "@typespec/openapi3";

import "./models/auth.tsp";
import "./models/admin.tsp";

using Http;
using Rest;
using OpenAPI;

@service(#{
  title: "ID Broker API",
})
@server("http://localhost:8080", "Local development server")
namespace IdBroker;

// ── Health Check ─────────────────────────────────────────

@route("/health")
@tag("Health")
interface Health {
  @get
  check(): HealthResponse;
}

// ── Authentication ───────────────────────────────────────

@route("/login")
@tag("Auth")
interface Login {
  /** email + login_challenge から認証方式を判定 */
  @post
  determineAuthMethod(@body body: LoginRequest): LoginResponse | ErrorResponse;
}

@route("/password-login")
@tag("Auth")
interface PasswordLogin {
  /** Kratos によるパスワード認証 */
  @post
  passwordLogin(@body body: PasswordLoginRequest): PasswordLoginResponse | ErrorResponse;
}

@route("/callback")
@tag("Auth")
interface Callback {
  /** External IdP コールバック */
  @get
  handleCallback(
    @query code: string,
    @query state: string,
  ): CallbackResponse | ErrorResponse;
}

// ── Consent ──────────────────────────────────────────────

@route("/consent")
@tag("Consent")
interface Consent {
  /** Hydra consent 処理 */
  @post
  handleConsent(@body body: ConsentRequest): ConsentResponse | ErrorResponse;
}

// ── Admin ────────────────────────────────────────────────

@route("/admin")
@tag("Admin")
interface Admin {
  /** ユーザー招待 */
  @route("/invite")
  @post
  inviteUser(@body body: InviteUserRequest): InviteUserResponse | ErrorResponse;
}
