import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { api } from "../lib/session";

// Mesmo catálogo nas regras de grupo, nos ajustes individuais e na simulação.
export function useAcoesAcesso() {
  // erro-silencioso: o hook devolve a consulta; quem o usa mostra o erro com ErroOpcoes (só rotula as ações)
  const catalogo = useQuery({ queryKey: ["permissoes"], queryFn: () => api.call(api.client.GET("/permissoes")) });
  const acoes = useMemo(() => (catalogo.data ?? []).flatMap((m) => m.itens.map((p) => ({ value: p.chave, label: `${m.modulo} · ${p.nome}` }))), [catalogo.data]);
  return { catalogo, acoes, falhou: catalogo.isError };
}
