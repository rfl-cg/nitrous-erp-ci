// SELETOR-63: a grade de lojas, um componente só para a faixa do topo (`menu`) e para a gaveta do celular.
import "./lojas.css";
import { MagnifyingGlass } from "@phosphor-icons/react";
import { useMemo, useState, type KeyboardEvent } from "react";
import { maskCNPJ } from "../lib/format";
import { levarFoco } from "../ui/useAbasTeclado";
import { lojaCombina, nomesRepetidos } from "./loja-marca-regras";
import { MarcaLoja } from "./MarcaLoja";
import { Microfone } from "../ui/Microfone";
import "../ui/sugestoes.css";

type Loja = { id: string; nome: string; cnpj?: string | null; ordem?: number };
/** A partir daqui a grade ganha o campo de filtro. */
const SEM_FILTRO_ATE = 6;

export default function GradeLojas({ lojas, atual, onEscolher, menu = false, focarFiltro = false }: {
  lojas: readonly Loja[];
  atual: string | undefined;
  onEscolher: (id: string, nome: string) => void;
  /** Na faixa é um menu de opção (setas andam, só a atual entra no Tab); na gaveta são botões comuns. */
  menu?: boolean;
  focarFiltro?: boolean;
}) {
  const [busca, setBusca] = useState("");
  const repetidos = useMemo(() => nomesRepetidos(lojas), [lojas]);
  const comFiltro = lojas.length > SEM_FILTRO_ATE;
  const vistas = comFiltro ? lojas.filter((l) => lojaCombina(l, busca)) : lojas;
  // o Tab para onde a seta parou (e começa na loja atual): Shift+Tab sai da grade em vez de voltar para a atual
  const [focada, setFocada] = useState<string>();
  const parada = [focada, atual].find((id) => vistas.some((l) => l.id === id)) ?? vistas[0]?.id;
  const setas = (e: KeyboardEvent<HTMLDivElement>) => {
    const itens = [...e.currentTarget.querySelectorAll<HTMLElement>(".lj-tile")];
    levarFoco(e, itens, itens.indexOf(e.target as HTMLElement), true);
  };
  return (
    <>
      {comFiltro && (
        // a mesma pílula de filtro das listas
        <label className="filter-input com-mic lj-filtro">
          <MagnifyingGlass className="ic" />
          <input type="search" aria-label="Filtrar lojas" placeholder="Filtrar lojas…" autoComplete="off" maxLength={120} autoFocus={focarFiltro} value={busca} onChange={(e) => setBusca(e.target.value)}
            onKeyDown={(e) => {
              if (e.key !== "ArrowDown") return;
              e.preventDefault();
              e.currentTarget.closest("label")?.parentElement?.querySelector<HTMLElement>(menu ? '.lj-tile[tabindex="0"]' : ".lj-tile")?.focus();
            }} />
          <Microfone aoTexto={setBusca} />
        </label>
      )}
      <div className="lj-grade" {...(menu && { role: "menu", "aria-label": "Suas lojas", onKeyDown: setas })}>
        {vistas.map((l) => {
          const cnpj = l.cnpj ? maskCNPJ(l.cnpj) : "";
          const rotulo = cnpj ? `${l.nome}, CNPJ ${cnpj}` : l.nome;
          return (
            <button key={l.id} type="button" className="lj-tile" title={rotulo} aria-label={rotulo} onClick={() => onEscolher(l.id, l.nome)} onFocus={() => setFocada(l.id)}
              {...(menu ? { role: "menuitemradio", "aria-checked": l.id === atual, tabIndex: l.id === parada ? 0 : -1 } : { "aria-current": l.id === atual ? ("true" as const) : undefined })}>
              <span className="lj-anel"><MarcaLoja loja={l} /></span>
              <span className="lj-nome">{l.nome}</span>
              {repetidos.has(l.id) && cnpj && <small>{cnpj}</small>}
            </button>
          );
        })}
      </div>
      {comFiltro && <p className="lj-vazio" role="status">{vistas.length ? "" : "Nenhuma loja com esse nome ou CNPJ."}</p>}
    </>
  );
}
