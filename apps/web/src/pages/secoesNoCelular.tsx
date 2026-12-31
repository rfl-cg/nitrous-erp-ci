// CEL-17B: o que as seções de Configurações fazem a mais no celular. O alto da seção é o do `Head` (CEL-17A, `configCabeca`).
import { useModoUI } from "../shell/modo-ui";
import { useSaidaSegura } from "../lib/saida-segura";
import { useConfirm } from "../ui/ui";

export const useNoCelular = () => useModoUI() === "celular";

function Guarda({ sujo }: { sujo: boolean }) {
  return useSaidaSegura(sujo).node;
}

/** Com alteração não salva, sair da seção pergunta antes: o gesto de voltar do celular é fácil de disparar sem querer. */
export function SemSalvarNoCelular({ sujo }: { sujo: boolean }) {
  return useNoCelular() ? <Guarda sujo={sujo} /> : null;
}

/**
 * Ação com efeito fora do sistema (mensagem, e-mail, entrega): no celular pergunta antes, porque o toque sem querer é fácil.
 * No computador e no tablet responde «sim» sem perguntar, como sempre. Renderize `node`.
 */
export function useConfirmarEnvio() {
  const { confirm, node } = useConfirm();
  const celular = useNoCelular();
  const perguntar = async (titulo: string, texto: string, acao: string) => !celular || confirm(titulo, texto, acao, false, "Cancelar", true);
  return { perguntar, node };
}
