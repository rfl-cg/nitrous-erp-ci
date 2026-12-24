// QUAL-39: o par «encerrar a sessão da conta e ir para a entrada» do portal do contador, escrito num lugar só. Quem tem sessão
// vencida (401) e o botão «Sair» usam este gancho; os redirecionamentos de quem nem tem sessão (`!temConta()`) só navegam.
import { useNavigate } from "@tanstack/react-router";
import { useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { sairConta } from "../../lib/contador";

/**
 * Devolve a função que apaga a sessão da conta (e a da empresa aberta) e leva o contador à entrada.
 * `limparCache: true` também esvazia o cache de consultas (o «Sair» de verdade: nada da carteira fica na memória da aba).
 */
export function useEncerrarSessaoDaConta() {
  const nav = useNavigate();
  const qc = useQueryClient();
  return useCallback((opcoes?: { limparCache?: boolean }) => {
    sairConta();
    if (opcoes?.limparCache) qc.clear();
    void nav({ to: "/contador/entrar" });
  }, [nav, qc]);
}
