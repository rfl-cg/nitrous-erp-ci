// A busca no alto das listas (sugestoes-63): o campo de sempre, que filtra a lista ao digitar, mais o microfone e as sugestões.
// Quem ignora as sugestões não vê diferença: nada vem destacado, e Enter sem escolher só fecha a lista (o filtro já está aplicado).
import { MagnifyingGlass, X } from "@phosphor-icons/react";
import { useEffect, useId, useRef, useState, type InputHTMLAttributes, type Ref } from "react";
import { soSemelhantes, tituloSemelhantes } from "../lib/trechos";
import { useReiniciarAoTrocar } from "../lib/useReiniciarAoTrocar";
import { useSugestoes } from "../lib/useSugestoes";
import { ListaSugestoes, setaDaLista } from "./ListaSugestoes";
import { Microfone } from "./Microfone";
import { Sugestao, type LinhaSugerida } from "./Sugestao";

export const MAX_SUGESTOES = 8;

export type SugestoesDaBusca<T> = {
  /** A mesma consulta da lista, com os mesmos filtros e `q`; só as primeiras `MAX_SUGESTOES` aparecem. */
  buscar: (q: string, sinal: AbortSignal) => Promise<readonly T[]>;
  linha: (t: T) => LinhaSugerida;
  /** O mesmo que abrir a linha da lista. */
  abrir: (t: T) => void;
};

type Props<T> = Omit<InputHTMLAttributes<HTMLInputElement>, "value" | "onChange" | "aria-label"> & {
  valor: string;
  aoMudar: (valor: string) => void;
  rotulo: string;
  ref?: Ref<HTMLInputElement>;
  /** Com texto, o botão «Limpar busca». */
  limpar?: boolean;
  /** Atalho do teclado, mostrado com o campo vazio. */
  atalho?: string;
  sugestoes?: SugestoesDaBusca<T>;
  /** Tela sem sessão: o microfone nunca consulta o servidor. */
  soNavegador?: boolean;
};

export function CampoBusca<T>({ valor, aoMudar, rotulo, ref, limpar, atalho, sugestoes, soNavegador, onKeyDown, onBlur, ...input }: Props<T>) {
  const id = useId();
  const [aberto, setAberto] = useState(false);
  const [ativo, setAtivo] = useState(-1);
  const campo = useRef<HTMLInputElement | null>(null);
  const fechar = useRef<ReturnType<typeof setTimeout>>(undefined);
  const { itens, termo } = useSugestoes<T>(valor, async (q, sinal) => (await sugestoes!.buscar(q, sinal)).slice(0, MAX_SUGESTOES), {
    parado: !sugestoes || !aberto,
    min: 2,
  });
  // resultado novo: nada destacado, para o Enter continuar sendo o da lista
  useReiniciarAoTrocar(itens, () => setAtivo(-1));
  useEffect(() => () => clearTimeout(fechar.current), []);
  const visivel = aberto && itens.length > 0;
  const escolher = (t: T) => {
    setAberto(false);
    sugestoes!.abrir(t);
  };
  const guardarRef = (el: HTMLInputElement | null) => {
    campo.current = el;
    if (typeof ref === "function") ref(el);
    else if (ref) ref.current = el;
  };
  return (
    <div className="filter-input com-mic" data-sem-teclado="só leva o foco ao campo, que o teclado alcança direto" onClick={(e) => e.target === e.currentTarget && campo.current?.focus()}>
      <MagnifyingGlass className="ic" aria-hidden="true" />
      <input
        {...input}
        ref={guardarRef}
        value={valor}
        aria-label={rotulo}
        autoComplete="off"
        enterKeyHint="search"
        aria-autocomplete={sugestoes ? "list" : undefined}
        aria-controls={visivel ? id : undefined}
        aria-activedescendant={visivel && ativo >= 0 ? `${id}-${ativo}` : undefined}
        onChange={(e) => {
          clearTimeout(fechar.current);
          aoMudar(e.target.value);
          setAberto(true);
          // o destaque era de outro texto: sem isto o Enter logo depois de digitar abria a sugestão antiga
          setAtivo(-1);
        }}
        onFocus={() => clearTimeout(fechar.current)}
        onClick={() => setAberto(true)}
        onBlur={(e) => {
          fechar.current = setTimeout(() => setAberto(false), 150);
          onBlur?.(e);
        }}
        onKeyDown={(e) => {
          onKeyDown?.(e);
          if (e.defaultPrevented || !sugestoes) return;
          if (e.key === "ArrowDown" && !aberto) return (e.preventDefault(), setAberto(true));
          if (!visivel) return;
          const seta = setaDaLista(e, ativo, itens.length);
          if (seta !== null) return setAtivo(seta);
          if (e.key !== "Enter") return;
          const t = itens[ativo];
          if (t !== undefined) (e.preventDefault(), escolher(t));
          else setAberto(false);
        }}
      />
      {limpar && valor ? (
        <button type="button" className="icon-btn" style={{ width: 22, height: 22 }} onClick={() => aoMudar("")} aria-label="Limpar busca">
          <X className="ic" />
        </button>
      ) : (
        !valor && atalho && <span className="kbd">{atalho}</span>
      )}
      <Microfone
        soNavegador={soNavegador}
        aoTexto={(t) => {
          aoMudar(t);
          setAberto(true);
          campo.current?.focus();
        }}
      />
      {visivel && (
        <ListaSugestoes
          id={id}
          rotulo={`Sugestões: ${rotulo}`}
          titulo={soSemelhantes(termo, itens) ? tituloSemelhantes(termo) : undefined}
          itens={itens}
          ativo={ativo}
          render={(t) => <Sugestao q={termo} {...sugestoes!.linha(t)} />}
          onEscolher={escolher}
          onFechar={() => setAberto(false)}
          foraDoTab
        />
      )}
    </div>
  );
}
