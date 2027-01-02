import { createContext, useContext } from "react";

// CD-44: o que a pessoa pode ver no console. Quem decide é a API (a rota fora do papel responde 404); isto só evita mostrar o que não abre.
export type Acesso = { papel: string; dono: boolean; ve: (tela: string) => boolean };
export const AcessoCtx = createContext<Acesso>({ papel: "dono", dono: true, ve: () => true });
export const useAcesso = () => useContext(AcessoCtx);

export const PAPEIS: Record<string, string> = { suporte: "Suporte", financeiro: "Financeiro", leitura: "Somente leitura" };

/** Sem papel na resposta, vale o dono: a API continua recusando o que não for permitido. */
export function acessoDe(eu: { papel?: string; telas?: string[] }): Acesso {
  const papel = eu.papel || "dono";
  const dono = papel === "dono";
  return { papel, dono, ve: (tela) => dono || (eu.telas ?? []).includes(tela) };
}
