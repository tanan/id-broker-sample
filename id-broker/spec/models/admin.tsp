using Http;

namespace IdBroker;

// ── Invite ───────────────────────────────────────────────

model InviteUserRequest {
  email: string;
  role: string;
}

model InviteUserResponse {
  @statusCode statusCode: 201;
  user_id: string;
  email: string;
  tenant_id: string;
  status: "invited";
}
