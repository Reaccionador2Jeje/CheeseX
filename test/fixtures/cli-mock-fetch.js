globalThis.fetch = async (input, options = {}) => {
  const url = new URL(String(input));
  const headers = new Headers(options.headers || {});
  let body = {};
  try { body = options.body ? JSON.parse(options.body) : {}; } catch {}
  const result = {
    ok: true,
    path: url.pathname,
    method: options.method || "GET",
    operator_authorized: headers.get("authorization") === "Bearer " + (process.env.CHEESEX_STORAGE_TOKEN || ""),
    rpc_secret_matches_env: Boolean(body.rpc_secret) && body.rpc_secret === process.env.CHEESEX_STORAGE_RPC_SECRET,
    s3_secret_matches_env: Boolean(body.s3_secret_key) && body.s3_secret_key === process.env.CHEESEX_STORAGE_S3_SECRET_KEY,
    invitation_code: body.invitation_code || null,
    version: body.version || null
  };
  return new Response(JSON.stringify(result), {
    status: 200,
    headers: { "content-type": "application/json" }
  });
};
