import { Empty, Field, Input, Spinner } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar } from "../../ui/ErroCarregar";
import { PeriodoPicker } from "../estoque/comum";
import { Paginacao } from "../../ui/Paginacao";
import "../marketing/marketing.css";
import "./roi.css";
import { ComMicrofone } from "../../ui/Microfone";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import {
  cabecalhosROI,
  extrasLinhaROI,
  moedaROI as moeda,
  pctROI as pct,
  rotuloBuscaROI,
  TAMANHO_ROI as tamanho,
  useROI,
  type LinhaROI as Linha,
  type TipoROI as Tipo,
} from "./roiRegras";

const RoiCelular = lazy(() => import("./celular/RoiCelular"));

export function ROI() {
  return <VistaPorModo celular={<RoiCelular />} mesa={<RoiMesa />} />;
}

function RoiMesa() {
  const { permitidas, tipo, definirAba, periodo, definirPeriodo, busca, buscar, pagina, paginar, relatorio, falhou } = useROI();
  return <section className="mk-page roi-page">
    <header className="mk-cabecalho"><h1>Retorno sobre investimento</h1></header>
    {!tipo ? <p>Você não tem permissão para consultar ROI.</p> : <>
      <nav aria-label="Tipo de investimento" className="mk-actions">
        {permitidas.map((s) => <button key={s.tipo} type="button" className={`btn ${tipo === s.tipo ? "primary" : ""}`}
          aria-pressed={tipo === s.tipo} onClick={() => { definirAba(s.tipo); buscar(""); paginar(1); }}>{s.nome}</button>)}
      </nav>
      <div className="mk-fields">
        <PeriodoPicker valor={periodo} onChange={(p) => { definirPeriodo(p); paginar(1); }} />
        <Field como="div" label={rotuloBuscaROI(tipo)}>
          <ComMicrofone aoTexto={(t) => { buscar(t); paginar(1); }}>
            <Input type="search" aria-label={rotuloBuscaROI(tipo)} value={busca} onChange={(e) => { buscar(e.target.value); paginar(1); }} />
          </ComMicrofone>
        </Field>
      </div>
      {tipo === "promocoes" && <p>Produtos com desconto no período, comparados aos mesmos produtos no período anterior de igual duração.</p>}
      {tipo === "compras" && <p>Compras emitidas no período e receitas de suas unidades vendidas até a data final.</p>}
      {relatorio.isPending && <Spinner />}
      {falhou && <ErroCarregar q={relatorio} oque="o ROI" />}
      <AvisoAtualizar q={relatorio} />
      {relatorio.data && (relatorio.data.total === 0 ? <Empty title="Nenhum investimento encontrado no período." /> : <>
        <TabelaROI tipo={tipo} linhas={relatorio.data.items ?? []} />
        <Paginacao pagina={pagina} total={relatorio.data.total} tamanho={tamanho} paginar={paginar} />
      </>)}
    </>}
  </section>;
}

function TabelaROI({ tipo, linhas }: { tipo: Tipo; linhas: Linha[] }) {
  const cabecalhos = cabecalhosROI(tipo);
  return <table className="mk-block-table roi-table" aria-label="Resultado do ROI">
    <thead><tr>{cabecalhos.map((c) => <th key={c} scope="col">{c}</th>)}</tr></thead>
    <tbody>{linhas.map((l) => <tr key={l.id}>
      <th scope="row">{l.nome}{l.parcial && <small className="roi-parcial" role="note"><br />Custo parcial: sem acesso a todas as lojas</small>}</th>
      {[moeda(l.receita), moeda(l.lucro), moeda(l.investimento), pct(l.roi_pct), ...extrasLinhaROI(tipo, l)].map((valor, i) =>
        <td key={cabecalhos[i + 1]} data-label={cabecalhos[i + 1]}>{valor}</td>)}
    </tr>)}</tbody>
  </table>;
}
