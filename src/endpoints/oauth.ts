import { fetchJson, postJson } from "../utils/api";

export type ChallengeVerifier = {
  codeChallenge: string;
  codeVerifier: string;
};

type OidcDiscovery = {
  authorization_endpoint: string;
};

export type LoginReq = {
  clientId: string;
  redirectUri: string;
  codeChallenge: string;
  state: string;
  nonce: string;
  scope?: string;
};

export type AuthorizeReq = {
  codeVerifier: string;
  code: string;
  redirectUri: string;
  state: string;
};

export type CommonResp = {
  ok: boolean;
  msg: string;
};

export type AuthorizeResp = {} & CommonResp;

function arrayToBase64Url(array: Uint8Array): string {
  let src = "";
  for (const num of array) {
    src += String.fromCharCode(num);
  }
  return btoa(src).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export class MyOAuthOidc {
  private discoveryPromise: Promise<OidcDiscovery> | null = null;

  constructor(
    private issuer: string,
    private authorizeEndpoint: string,
  ) {}

  public async genChallengeVerifier(len: number): Promise<ChallengeVerifier> {
    const bytes = new Uint8Array(len);
    crypto.getRandomValues(bytes);
    const verifier = arrayToBase64Url(bytes);

    const hashBuffer = await crypto.subtle.digest(
      "SHA-256",
      new TextEncoder().encode(verifier),
    );
    const challenge = arrayToBase64Url(new Uint8Array(hashBuffer));

    return { codeChallenge: challenge, codeVerifier: verifier };
  }

  public async redirectLogin(req: LoginReq) {
    const issuer = this.issuer.replace(/\/+$/, "");
    this.discoveryPromise ??= fetchJson<OidcDiscovery>(
      `${issuer}/.well-known/openid-configuration`,
    );
    let discovery: OidcDiscovery;
    try {
      discovery = await this.discoveryPromise;
    } catch (err) {
      this.discoveryPromise = null;
      throw err;
    }
    const params = new URLSearchParams({
      response_type: "code",
      client_id: req.clientId,
      redirect_uri: req.redirectUri,
      scope: req.scope || "openid profile",
      code_challenge: req.codeChallenge,
      code_challenge_method: "S256",
      state: req.state,
      nonce: req.nonce,
    });
    window.location.replace(`${discovery.authorization_endpoint}?${params}`);
  }

  public async authorize(req: AuthorizeReq): Promise<AuthorizeResp> {
    const resp = await postJson<AuthorizeResp>(this.authorizeEndpoint, req);
    if (resp.ok === false) {
      throw new Error(resp.msg || "authorization failed");
    }
    return resp;
  }
}

export const oAuthSdk = new MyOAuthOidc(
  import.meta.env.VITE_OAUTH_ISSUER as string,
  "/api/authorize",
);
