import { avisarFalha } from "../lib/avisar-falha";
import { useToast } from "./ui";

/**
 * ROB-86: o `catch` que faltava nos manipuladores `async` que chamam a API (excluir, revogar, enviar, copiar o link…). Sem ele, a recusa da API
 * (409, 403, rede) vira promessa rejeitada e nada diz à pessoa que a ação não aconteceu. Uso:
 *   const avisar = useAvisarFalha();
 *   const excluir = avisar(async (id: string) => { await api.call(…); invalidar(); toast("Excluído"); }, "Não foi possível excluir.");
 * A função devolvida mostra `toast(msgErro(e, padrao), "erro")` quando a ação falha e não relança. O núcleo, testado em node, é `avisarFalha`
 * (lib/avisar-falha.ts). Para baixar arquivo use `useBaixarArquivo`; para a trava de reenvio do botão, `useAcaoUnica` (as duas se combinam).
 * A guarda `scripts/check-acao-sem-aviso.mjs` reprova o manipulador `async` novo sem `try`/`.catch`/este gancho.
 */
export function useAvisarFalha() {
  const toast = useToast();
  return <A extends unknown[]>(acao: (...a: A) => Promise<void> | void, padrao: string) => avisarFalha(acao, padrao, (m) => toast(m, "erro"));
}
