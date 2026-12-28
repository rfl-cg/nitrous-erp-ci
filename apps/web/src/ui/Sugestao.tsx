// Uma sugestão de busca: o trecho digitado em destaque; produto com foto (a do sistema) e cada número com o próprio título
// (docs/DESIGN-UI.md §2, «Linha de produto»).
import { trechos } from "../lib/trechos";
import { FotoProduto } from "./FotoProduto";
import { ColunasProduto, type ColunaProduto } from "./LinhaProduto";
import "./sugestoes.css";

export type LinhaSugerida = {
  titulo: string;
  detalhe?: string | null;
  /** Só em produto: o `foto_id` (`null` mostra o quadro padrão). Ausente, a sugestão não tem foto. */
  foto?: string | null;
  colunas?: (ColunaProduto | false | null | undefined)[];
};

export function Destaque({ texto, q }: { texto: string; q: string }) {
  return <>{trechos(texto, q).map((p, i) => (p.achou ? <mark key={i}>{p.t}</mark> : p.t))}</>;
}

/** O mesmo destaque na linha da própria lista, nas buscas sem sugestão suspensa. O `span` mantém o texto inteiro onde a célula é flexível. */
export function DestaqueNaLista({ texto, q }: { texto: string; q: string }) {
  if (!q.trim()) return <>{texto}</>;
  return <span className="realce-busca"><Destaque texto={texto} q={q} /></span>;
}

/** Opção de um campo de busca: o nome e, embaixo, o documento ou o código, com o digitado em destaque. */
export function PessoaSugerida({ nome, documento, q }: { nome: string; documento?: string | null; q: string }) {
  return (
    <>
      <Destaque texto={nome} q={q} />
      {documento && <small><Destaque texto={documento} q={q} /></small>}
    </>
  );
}

export function Sugestao({ q, titulo, detalhe, foto, colunas }: LinhaSugerida & { q: string }) {
  return (
    <span className="sug">
      {foto !== undefined && <FotoProduto id={foto} w={96} className="cp-foto-mini" />}
      <span className="sug-texto">
        <span className="sug-titulo"><Destaque texto={titulo} q={q} /></span>
        {detalhe && <small><Destaque texto={detalhe} q={q} /></small>}
      </span>
      {!!colunas?.some(Boolean) && <ColunasProduto colunas={colunas} total={false} />}
    </span>
  );
}
