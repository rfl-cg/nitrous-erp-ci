import { useEffect, useRef, useState } from "react";
import { criarBuscaAtrasada, PAUSA_DA_BUSCA } from "./busca-atrasada";

export type Sugeridos<T> = {
  itens: T[];
  /** O texto que trouxe `itens` (pode estar atrás do digitado enquanto a próxima consulta não chega). */
  termo: string;
  buscando: boolean;
};

const vazio = { itens: [], termo: "", buscando: false };

/**
 * As sugestões do que está sendo digitado. A lista anterior fica na tela até a nova chegar (nada pisca); resposta atrasada é
 * descartada e a consulta anterior, cancelada pelo `AbortSignal`.
 */
export function useSugestoes<T>(q: string, buscar: (q: string, sinal: AbortSignal) => Promise<T[]>, { parado = false, min = 1, ms = PAUSA_DA_BUSCA, aoResultado, aoErro }: {
  parado?: boolean;
  min?: number;
  ms?: number;
  aoResultado?: (itens: T[], termo: string) => void;
  aoErro?: (erro: unknown) => void;
} = {}): Sugeridos<T> {
  const [estado, setEstado] = useState<Sugeridos<T>>(vazio);
  // as funções vêm novas a cada render: a busca só recomeça quando muda o texto
  const atuais = useRef({ buscar, aoResultado, aoErro });
  atuais.current = { buscar, aoResultado, aoErro };
  const [motor] = useState(() => criarBuscaAtrasada<T[]>({
    ms,
    buscar: (t, sinal) => atuais.current.buscar(t, sinal),
    aoResultado: (itens, termo) => {
      atuais.current.aoResultado?.(itens, termo);
      setEstado({ itens, termo, buscando: false });
    },
    aoErro: (e) => {
      setEstado((s) => ({ ...s, buscando: false }));
      atuais.current.aoErro?.(e);
    },
  }));
  const termo = q.trim();
  const ativa = !parado && termo.length >= min;
  useEffect(() => {
    if (!ativa) {
      motor.cancelar();
      setEstado(vazio);
      return;
    }
    setEstado((s) => (s.buscando ? s : { ...s, buscando: true }));
    motor.pedir(termo);
  }, [motor, termo, ativa]);
  useEffect(() => () => motor.cancelar(), [motor]);
  // texto apagado: nada da busca anterior aparece nem por um quadro
  return ativa ? estado : vazio;
}
