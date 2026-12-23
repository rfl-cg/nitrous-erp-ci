import type { APIRequestContext } from "@playwright/test";
import { API_BASE } from "./helpers/ambiente";

/**
 * Endereço público da API para os specs que falam com ela direto, fora do proxy `/v1` da web (OAuth e MCP).
 * Ordem: E2E_API_URL; senão, o que a própria API informa pelo proxy `/mcp` da web (a pilha de cada agente
 * funciona só com E2E_WEB_URL); senão, a API de desenvolvimento e da CI (localhost:8080).
 */
export async function apiUrl(request: APIRequestContext): Promise<string> {
  if (API_BASE) return API_BASE;
  try {
    const r = await request.post("/mcp", { data: {}, failOnStatusCode: false });
    const m = /resource_metadata="([^"]+)"/.exec(r.headers()["www-authenticate"] ?? "");
    if (m) return new URL(m[1]).origin;
  } catch {
    // sem proxy: cai no endereço padrão
  }
  return "http://localhost:8080";
}
