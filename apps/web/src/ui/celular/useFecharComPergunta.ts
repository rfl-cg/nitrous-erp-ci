// Folha com quantidades digitadas (CEL-10): fechar por «Fechar», arrasto, toque fora, Esc ou «voltar» do aparelho
// pergunta antes de descartar (`useSaidaSegura`). Enquanto há o que perder, uma camada por cima da folha segura o
// «voltar» e o Esc; assim a entrada da folha no histórico continua lá quando a resposta é «Continuar editando».
import { useRef, useState } from "react";
import { useSaidaSegura } from "../../lib/saida-segura";
import { historicoAssentado, useLayer } from "../layers";

/** `camada`: quando o «voltar» do aparelho e o Esc perguntam por aqui. Padrão: com algo digitado; uma tela em etapas passa
 *  «na primeira etapa» (nas outras o «voltar» desce a etapa). */
export function useFecharComPergunta(sujo: boolean, fechar: () => void, camada = sujo) {
  const saida = useSaidaSegura(sujo);
  /** Ponha num `<span hidden>` dentro da folha. */
  const ref = useRef<HTMLSpanElement>(null);
  const [pausa, setPausa] = useState(false);
  const [aberta, setAberta] = useState(false);
  const perguntando = useRef(false);

  const pedir = async () => {
    if (perguntando.current) return;
    perguntando.current = true;
    setAberta(true);
    const sair = await saida.confirmar();
    perguntando.current = false;
    setAberta(false);
    if (sair) fechar();
    else await historicoAssentado(); // a pergunta tira a entrada dela antes de a camada empilhar a sua de novo
    setPausa(false);
  };
  useLayer(
    camada && !pausa,
    ref,
    () => {
      setPausa(true);
      void pedir();
    },
    false,
    true,
  );
  return { ref, pedir: () => void pedir(), node: saida.node, aberta, liberar: saida.liberar };
}
