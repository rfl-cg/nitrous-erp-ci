// DUP-188: o chip «Rótulo: valor» das barras de filtro, que abre um Popover com as opções (a escolhida marcada e «Limpar»).
// Cada lista escrevia o seu; aqui está o único. O botão é `chip` (`on` com valor), `aria-expanded`, com as mesmas classes de sempre
// (`it`, `h`, `sep`, `chk`); o foco, o fechar e o modo de toque (Sheet) são os do `Popover`.
// Duas formas de uso:
//  - lista de opções: `opcoes` + `aoEscolher` (chamado com o valor escolhido, ou com `padrao` no «Limpar»);
//  - conteúdo próprio (busca de fornecedor, campo de texto): `children`, com `ativo` e `texto` dizendo o que o botão mostra.
// O chip de ALTERNAR (`aria-pressed`, sem Popover) é outra coisa e não passa por aqui.
import { CheckCircle, Plus, X } from "@phosphor-icons/react";
import { useState, type ReactNode } from "react";
import { contemPalavras, MUITAS_OPCOES } from "../lib/trechos";
import { ComMicrofone } from "./Microfone";
import { Popover } from "./ui";
import "./chip-filtro.css";

export type OpcaoChip = { value: string; label: string };

type Props = {
  rotulo: string;
  /** Valor escolhido. Vazio (ou igual a `padrao`) é «sem filtro». */
  valor?: string;
  opcoes?: OpcaoChip[];
  /** Recebe o valor da opção, ou `padrao` quando a pessoa limpa. */
  aoEscolher?: (valor: string) => void;
  /** Valor que significa «sem filtro» (o chip só fica «on» quando o valor é outro). */
  padrao?: string;
  /** Lista longa: limita a altura do menu e rola dentro dele. Sem isto o menu não ganha moldura. */
  alturaMax?: number;
  /** Mostra o título (`.h`) acima das opções e o separador (`.sep`) antes do «Limpar». */
  comTitulo?: boolean;
  /** Texto da opção escolhida quando ela sumiu da lista (ex.: «…»). Sem isto fica vazio. */
  ausente?: string;
  /** Lista fixa sem «Limpar» (a opção «Todas» já faz isso). */
  semLimpar?: boolean;
  /** Para o conteúdo próprio: se o chip está «on». Na lista é `valor !== padrao`. */
  ativo?: boolean;
  /** O que aparece em negrito depois do rótulo. Na lista é o rótulo da opção escolhida. */
  texto?: ReactNode;
  /** Conteúdo próprio do menu, no lugar da lista de opções. */
  children?: (fechar: () => void) => ReactNode;
};

/** Lista longa: campo de busca acima das opções; as opções continuam os mesmos botões. */
function ComBusca({ rotulo, opcoes, opcao }: { rotulo: string; opcoes: OpcaoChip[]; opcao: (o: OpcaoChip) => ReactNode }) {
  const [q, setQ] = useState("");
  const vistas = q.trim() ? opcoes.filter((o) => contemPalavras(o.label, q)) : opcoes;
  return (
    <>
      <div className="chip-busca">
        <ComMicrofone aoTexto={setQ}>
          <input value={q} onChange={(e) => setQ(e.target.value)} aria-label={`Buscar em ${rotulo}`} placeholder="Buscar opção" autoComplete="off" enterKeyHint="search"
            onKeyDown={(e) => {
              // seta para baixo desce às opções; Enter só escolhe quando sobrou uma
              const itens = e.currentTarget.closest(".chip-busca")?.parentElement?.querySelectorAll<HTMLButtonElement>("button.it[data-opcao]");
              if (e.key === "ArrowDown") (e.preventDefault(), e.stopPropagation(), itens?.[0]?.focus());
              else if (e.key === "Enter") (e.preventDefault(), vistas.length === 1 && itens?.[0]?.click());
            }} />
        </ComMicrofone>
      </div>
      {vistas.map(opcao)}
      {vistas.length === 0 && <p className="chip-vazio" role="status">Nenhuma opção com esse texto.</p>}
    </>
  );
}

export function ChipFiltro({ rotulo, valor = "", opcoes = [], aoEscolher, padrao = "", alturaMax, comTitulo, ausente, semLimpar, ativo, texto, children }: Props) {
  const on = ativo ?? valor !== padrao;
  const mostrado = texto ?? opcoes.find((o) => o.value === valor)?.label ?? ausente;
  const lista = (fechar: () => void) => {
    const escolher = (v: string) => (aoEscolher?.(v), fechar());
    const limpar = (
      <button className="it" onClick={() => escolher(padrao)}>
        <X className="ic" />
        Limpar
      </button>
    );
    const opcao = (o: OpcaoChip) => (
      <button key={o.value} className="it" data-opcao onClick={() => escolher(o.value)}>
        {o.label}
        {valor === o.value && <CheckCircle className="ic chk" />}
      </button>
    );
    const corpo = (
      <>
        {comTitulo && <div className="h">{rotulo}</div>}
        {opcoes.length > MUITAS_OPCOES ? <ComBusca rotulo={rotulo} opcoes={opcoes} opcao={opcao} /> : opcoes.map(opcao)}
        {valor !== padrao &&
          !semLimpar &&
          (comTitulo ? (
            <>
              <div className="sep" />
              {limpar}
            </>
          ) : (
            limpar
          ))}
      </>
    );
    return alturaMax ? <div style={{ maxHeight: alturaMax, overflow: "auto" }}>{corpo}</div> : corpo;
  };
  return (
    <Popover
      trigger={({ toggle, ref, open }) => (
        <button ref={ref} className={`chip ${on ? "on" : ""}`} onClick={toggle} aria-expanded={open}>
          {on ? (
            <>
              {rotulo}: <b>{mostrado}</b>
            </>
          ) : (
            <>
              <Plus className="ic" />
              {rotulo}
            </>
          )}
        </button>
      )}
    >
      {(fechar) => (children ? children(fechar) : lista(fechar))}
    </Popover>
  );
}
