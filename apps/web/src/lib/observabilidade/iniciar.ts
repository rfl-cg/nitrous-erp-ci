import type { Schemas } from "@nitrous/api-client";
import type { ErrorInfo } from "react";
import { criarAvisos } from "../store-externo.ts";

type ConfigWeb = Schemas["ConfigWebObservabilidade"];
type CapturarReact = (erro: unknown, info: ErrorInfo) => string;
/** A rota aberta como modelo («/vendas/vendas/$id»), nunca o endereço com ids ou buscas. */
type Tela = () => string | undefined;
type SDK = { iniciar: (config: ConfigWeb, token: () => string | null, tela?: Tela) => CapturarReact };

let capturarReact: CapturarReact | undefined;
const eventos = new WeakMap<object, string>();
const avisos = criarAvisos();

export const relatosDisponiveis = () => !!capturarReact;
export const observarRelatos = avisos.assinar;

export function registrarErroDaTela(erro: unknown, info: ErrorInfo = { componentStack: "" }) {
  if (typeof erro !== "object" || !erro) return capturarReact?.(erro, info);
  const id = eventos.get(erro) ?? capturarReact?.(erro, info);
  if (id) eventos.set(erro, id);
  return id;
}

export function capturarErroReact(erro: unknown, info: ErrorInfo) {
  // Mantém o diagnóstico do React e o fallback do roteador.
  console.error(erro, info.componentStack);
  registrarErroDaTela(erro, info);
}

export async function carregarObservabilidade(
  consultar: typeof fetch,
  token: () => string | null,
  importar: () => Promise<SDK> = () => import("./sentry"),
  tela?: Tela,
) {
  try {
    const res = await consultar("/v1/publico/observabilidade", { credentials: "omit", cache: "no-store" });
    if (capturarReact || !res.ok) return;
    const config: ConfigWeb = await res.json();
    if (typeof config.dsn !== "string" || !config.dsn.trim()) return;
    const sdk = await importar();
    if (capturarReact) return;
    capturarReact = sdk.iniciar(config, token, tela);
    avisos.avisar();
  } catch {
    // melhor-esforço: Sem rede ou com falha no SDK, o ERP continua funcionando normalmente.
  }
}

export function agendarObservabilidade(token: () => string | null, tela?: Tela) {
  const iniciar = () => {
    if (!capturarReact) void carregarObservabilidade(fetch, token, undefined, tela);
  };
  window.addEventListener("online", iniciar);
  if (typeof window.requestIdleCallback === "function") window.requestIdleCallback(iniciar, { timeout: 5_000 });
  else window.setTimeout(iniciar, 1_000);
}
