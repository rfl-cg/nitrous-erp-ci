// Fechar uma janela com dado digitado. No celular ela é uma folha: fechar (botão, toque fora, arrasto, «voltar» do aparelho)
// pergunta antes de descartar. No computador e no tablet fecha como sempre.
import { useModoUI } from "../../shell/modo-ui";
import { useFecharComPergunta } from "../../ui/celular/useFecharComPergunta";

export function useSaidaDaFolha(sujo: boolean, fechar: () => void) {
  const celular = useModoUI() === "celular";
  const s = useFecharComPergunta(celular && sujo, fechar);
  return {
    celular,
    fechar: celular && sujo ? s.pedir : fechar,
    /** Vai dentro da janela. */
    marca: celular ? <span hidden ref={s.ref} /> : null,
    node: s.node,
    /** Antes de uma navegação do próprio envio, que não deve perguntar pelo texto já gravado. */
    liberar: s.liberar,
  };
}
