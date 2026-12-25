// A ponte com o navigator.credentials (passkey do console). A API manda e recebe os campos binários em base64url; a conversão fica
// aqui, sem biblioteca. A conferência de verdade (origem, desafio, assinatura, contador) é toda do servidor.

type Json = Record<string, unknown>;

const paraBytes = (s: string) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
const paraTexto = (b: ArrayBuffer) => btoa(String.fromCharCode(...new Uint8Array(b))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");

export const temPasskey = () => typeof window.PublicKeyCredential === "function" && !!navigator.credentials;

const comIds = (lista: unknown) => (lista as { id: string }[] | undefined)?.map((c) => ({ ...c, id: paraBytes(c.id) }));

function envelope(c: PublicKeyCredential, response: Json): Json {
  return { id: c.id, rawId: paraTexto(c.rawId), type: c.type, clientExtensionResults: {}, response };
}

/** Cria a passkey no aparelho e devolve a resposta que a API confere. */
export async function criarPasskey(opcoes: Json): Promise<Json> {
  const user = opcoes.user as { id: string };
  const publicKey = { ...opcoes, challenge: paraBytes(opcoes.challenge as string), user: { ...user, id: paraBytes(user.id) }, excludeCredentials: comIds(opcoes.excludeCredentials) };
  const c = (await navigator.credentials.create({ publicKey: publicKey as unknown as PublicKeyCredentialCreationOptions })) as PublicKeyCredential;
  const r = c.response as AuthenticatorAttestationResponse;
  return envelope(c, { clientDataJSON: paraTexto(r.clientDataJSON), attestationObject: paraTexto(r.attestationObject), transports: r.getTransports?.() ?? [] });
}

/** Pede a assinatura de uma passkey já registrada. */
export async function usarPasskey(opcoes: Json): Promise<Json> {
  const publicKey = { ...opcoes, challenge: paraBytes(opcoes.challenge as string), allowCredentials: comIds(opcoes.allowCredentials) };
  const c = (await navigator.credentials.get({ publicKey: publicKey as unknown as PublicKeyCredentialRequestOptions })) as PublicKeyCredential;
  const r = c.response as AuthenticatorAssertionResponse;
  return envelope(c, {
    clientDataJSON: paraTexto(r.clientDataJSON),
    authenticatorData: paraTexto(r.authenticatorData),
    signature: paraTexto(r.signature),
    userHandle: r.userHandle ? paraTexto(r.userHandle) : undefined,
  });
}

/** O navegador recusa com NotAllowedError quando a pessoa cancela ou o tempo acaba. */
export const passkeyCancelada = (e: unknown) => e instanceof DOMException && (e.name === "NotAllowedError" || e.name === "AbortError");
