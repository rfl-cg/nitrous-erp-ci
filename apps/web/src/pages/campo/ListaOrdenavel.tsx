import { DotsSixVertical } from "@phosphor-icons/react";
import { Fragment, useEffect, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from "react";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import "./crm-campo.css";

type Props<T> = {
  itens: T[];
  id: (t: T) => string;
  nome: (t: T) => string;
  /** Item que não anda (visita já feita): fica onde está, no começo. */
  travado?: (t: T) => boolean;
  /** Quem desenha a linha (o `<li>` inteiro): recebe a alça, ações sem arrasto (subir/descer), a posição e o `ref` que a lista precisa para medir o arrasto. */
  linha: (
    t: T,
    ctx: {
      alca: ReactNode;
      posicao: number;
      liRef: (el: HTMLLIElement | null) => void;
      arrastando: boolean;
      alvo: boolean;
      podeSubir: boolean;
      podeDescer: boolean;
      moverCima: () => void;
      moverBaixo: () => void;
    },
  ) => ReactNode;
  classeLista?: string;
  onMudou: (ids: string[]) => void;
  desabilitado?: boolean;
  testid?: string;
};

/**
 * Lista que o vendedor reordena arrastando pela alça (mouse e toque) ou com as setas do teclado quando a alça tem o foco.
 * Só mexe na ordem de quem não está travado; entrega a nova ordem em `onMudou` e a tela decide gravar.
 */
export function ListaOrdenavel<T>({ itens, id, nome, travado, linha, classeLista, onMudou, desabilitado, testid }: Props<T>) {
  // Só a ordem é local. Um check-in muda a parada sem mudar seu identificador.
  const [posicoes, setOrdem] = useState<string[]>(() => itens.map(id));
  const atuais = new Map(itens.map((item) => [id(item), item]));
  const ordem = posicoes.map((chave) => atuais.get(chave)).filter((item): item is T => item !== undefined);
  const [arrasto, setArrasto] = useState<{ de: number; para: number } | null>(null);
  const nos = useRef(new Map<string, HTMLLIElement>());
  const foco = useRef<string | null>(null);
  const chaves = itens.map(id).join("|");
  useReiniciarAoTrocar(chaves, () => setOrdem(itens.map(id)));
  const minimo = useMemo(() => {
    let n = 0;
    ordem.forEach((t, i) => { if (travado?.(t)) n = i + 1; });
    return n;
  }, [ordem, travado]);

  useEffect(() => {
    if (foco.current) nos.current.get(foco.current)?.querySelector<HTMLButtonElement>(".rv-grip")?.focus();
  });

  const mover = (de: number, para: number) => {
    const alvo = Math.max(minimo, Math.min(ordem.length - 1, para));
    if (alvo === de || de < minimo) return;
    const nova = ordem.slice();
    const [t] = nova.splice(de, 1);
    nova.splice(alvo, 0, t!);
    setOrdem(nova.map(id));
    onMudou(nova.map(id));
  };

  const aoTeclar = (e: KeyboardEvent<HTMLButtonElement>, i: number, chave: string) => {
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    e.preventDefault();
    foco.current = chave;
    mover(i, i + (e.key === "ArrowUp" ? -1 : 1));
  };

  const alvoDe = (y: number) => {
    let melhor = ordem.length - 1;
    for (let i = 0; i < ordem.length; i++) {
      const r = nos.current.get(id(ordem[i]!))?.getBoundingClientRect();
      if (r && y < r.top + r.height / 2) { melhor = i; break; }
    }
    return Math.max(minimo, melhor);
  };

  const iniciar = (e: PointerEvent<HTMLButtonElement>, i: number) => {
    if (desabilitado || i < minimo) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    setArrasto({ de: i, para: i });
  };
  const arrastar = (e: PointerEvent<HTMLButtonElement>) => {
    if (arrasto) setArrasto({ de: arrasto.de, para: alvoDe(e.clientY) });
  };
  const soltar = () => {
    if (!arrasto) return;
    const { de, para } = arrasto;
    setArrasto(null);
    foco.current = null;
    mover(de, para);
  };

  return (
    <ul className={classeLista ?? "rv-list"} data-testid={testid} aria-label="Visitas na ordem">
      {ordem.map((t, i) => {
        const chave = id(t);
        const preso = (travado?.(t) ?? false) || !!desabilitado;
        const alca = (
          <button
            type="button"
            className="rv-grip"
            aria-label={`Reordenar ${nome(t)}. As setas para cima e para baixo movem`}
            disabled={preso}
            onPointerDown={(e) => iniciar(e, i)}
            onPointerMove={arrastar}
            onPointerUp={soltar}
            onPointerCancel={() => setArrasto(null)}
            onKeyDown={(e) => aoTeclar(e, i, chave)}
            onBlur={() => { if (foco.current === chave) foco.current = null; }}
            data-testid="crm-alca"
          >
            <DotsSixVertical className="ic" weight="bold" />
          </button>
        );
        const liRef = (el: HTMLLIElement | null) => { if (el) nos.current.set(chave, el); else nos.current.delete(chave); };
        const podeSubir = !preso && i > minimo;
        const podeDescer = !preso && i < ordem.length - 1;
        return (
          <Fragment key={chave}>
            {linha(t, {
              alca,
              posicao: i + 1,
              liRef,
              arrastando: arrasto?.de === i,
              alvo: !!arrasto && arrasto.para === i && arrasto.de !== i,
              podeSubir,
              podeDescer,
              moverCima: () => mover(i, i - 1),
              moverBaixo: () => mover(i, i + 1),
            })}
          </Fragment>
        );
      })}
      {arrasto && arrasto.para !== arrasto.de && <li className="rv-soltar" aria-hidden="true">Solte aqui para ser a parada {arrasto.para + 1}</li>}
    </ul>
  );
}
