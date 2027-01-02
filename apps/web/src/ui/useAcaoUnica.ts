import { useCallback, useEffect, useRef, useState } from "react";
import { rodarUmaVez } from "../lib/acao-unica";

/**
 * ROB-84: a trava de reenvio do botão «Salvar» (e de «Gravar», «Enviar», «Criar», «Confirmar», «Emitir»). `executar` roda a ação e
 * ignora a chamada que chegar enquanto ela roda (a guarda é um `ref`, então o duplo clique ou o toque repetido no mesmo instante
 * também cai fora, antes do re-render); `ocupado` é só para o botão: `disabled={ocupado}` e `aria-busy={ocupado}`. O texto do botão
 * não muda. O erro da ação é propagado (o `catch` e o aviso da tela seguem como eram) e a trava sempre volta no fim. O núcleo, testado
 * em node, é `rodarUmaVez` (lib/acao-unica.ts). A guarda `scripts/check-salvar-unico.mjs` reprova o botão novo sem trava.
 * Rota que mexe em saldo continua com `useIntencao` (lib/idempotencia.ts): as duas defesas se somam.
 */
export function useAcaoUnica<A extends unknown[]>(acao: (...a: A) => Promise<void>): { executar: (...a: A) => Promise<void>; ocupado: boolean } {
  const guarda = useRef({ emAndamento: false });
  const montado = useRef(true);
  const ultima = useRef(acao);
  ultima.current = acao;
  const [ocupado, setOcupado] = useState(false);
  useEffect(() => {
    montado.current = true;
    return () => {
      montado.current = false;
    };
  }, []);
  const executar = useCallback(async (...a: A) => {
    await rodarUmaVez(guarda.current, () => ultima.current(...a), { aoMudar: setOcupado, montado: () => montado.current });
  }, []);
  return { executar, ocupado };
}
