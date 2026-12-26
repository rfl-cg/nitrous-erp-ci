// RV-09: preferências de tela de cada pessoa, salvas na conta (valem em todos os aparelhos). Hoje só o dock (RV-04 consome).
import type { Schemas } from "@nitrous/api-client";
import { useCallback, useEffect, useSyncExternalStore } from "react";
import { areaLocal } from "./armazenamento.ts";
import { criarLojaPreferencias } from "./preferencias-ui-loja.ts";
import { qc } from "./query-client";
import { api, session, useMe, type Me } from "./session";

export type PreferenciasUI = Omit<Schemas["PreferenciasUI"], "$schema">;
export type ChavePreferenciaUI = keyof PreferenciasUI;

const loja = criarLojaPreferencias<PreferenciasUI>({
  transporte: {
    ler: () => api.call(api.client.GET("/eu/preferencias")),
    gravar: (chave, valor) =>
      api.call(api.client.PUT("/eu/preferencias/{chave}", { params: { path: { chave: chave as ChavePreferenciaUI } }, body: valor as Record<string, unknown>, keepalive: true })),
    apagar: (chave) => api.call(api.client.DELETE("/eu/preferencias/{chave}", { params: { path: { chave: chave as ChavePreferenciaUI } }, keepalive: true })),
  },
  // a sessão de agora: o logout zera o token e o login limpa a cache do «quem sou eu»
  quem: () => (session.token ? (qc.getQueryData<Me>(["me"])?.user_id ?? null) : null),
  armazenamento: areaLocal,
  // keepalive: a gravação feita ao fechar ou recarregar a aba não é cancelada pelo navegador
});

if (typeof document !== "undefined") {
  document.addEventListener("visibilitychange", () => document.visibilityState === "hidden" && loja.descarregar());
  window.addEventListener("pagehide", () => loja.descarregar());
}

const nada = () => () => {};

/**
 * Uma preferência de tela da pessoa logada: `[valor, definir, restaurar]`. Pinta com o que o aparelho guardou, lê a conta uma vez
 * por carga do app e grava no servidor 0,5 s depois da última mudança. Sem pessoa logada, vale o padrão e nada é gravado.
 */
export function usePreferenciaUI<K extends ChavePreferenciaUI>(chave: K, padrao: NonNullable<PreferenciasUI[K]>) {
  const usuario = useMe().data?.user_id;
  useEffect(() => {
    if (usuario) void loja.garantir(usuario);
  }, [usuario]);
  const valor = useSyncExternalStore(usuario ? loja.assinar : nada, () => (usuario ? loja.obter(usuario, chave) : undefined));
  const definir = useCallback((v: NonNullable<PreferenciasUI[K]>) => usuario && loja.definir(usuario, chave, v), [usuario, chave]);
  const restaurar = useCallback(() => usuario && loja.definir(usuario, chave, undefined), [usuario, chave]);
  return [valor ?? padrao, definir, restaurar] as const;
}
