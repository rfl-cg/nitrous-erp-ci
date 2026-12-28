import { type Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { brl } from "../../lib/format";
import { porcentoDecimal } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { Empty, Field, Input, Spinner } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { periodoDoMes, PeriodoPicker } from "../estoque/comum";
import { Paginacao } from "../../ui/Paginacao";
import "../marketing/marketing.css";
import "./roi.css";
import { useCustoOculto } from "../../lib/listas-apoio";
import { ComMicrofone } from "../../ui/Microfone";

const secoes = [
  { tipo: "campanhas", nome: "Campanhas" },
  { tipo: "promocoes", nome: "Promoções" },
  { tipo: "compras", nome: "Compras" },
] as const;
type Tipo = typeof secoes[number]["tipo"];
type Linha = Schemas["LinhaRelatorioROI"];
const tamanho = 25;
const moeda = (valor?: string | null) => valor == null || valor === "" ? "—" : brl(Number(valor)); // custo-58: oculto vem vazio
const pct = (valor?: string | null) => valor == null ? "—" : porcentoDecimal(Number(valor));
const colunas = {
  campanhas: ["Vendas", "Ticket médio", "Custo por venda"],
  promocoes: ["Lucro anterior", "Lucro extra"],
  compras: ["Recuperado", "A recuperar", "Dias restantes estimados"],
};

export function ROI() {
  const can = useCan();
  const custoOculto = useCustoOculto(); // o ROI de compras é o valor pago nelas: a API recusa
  const permitidas = secoes.filter(({ tipo }) => can("relatorios.custos.ver") && (tipo === "compras"
    ? can("relatorios.estoque.ver") && !custoOculto
    : can("relatorios.vendas.ver") && (tipo !== "campanhas" || can("marketing.campanhas.ver|marketing.campanhas.editar"))));
  const [aba, definirAba] = useState<Tipo>("campanhas");
  const tipo = permitidas.find((s) => s.tipo === aba)?.tipo ?? permitidas[0]?.tipo;
  const [periodo, definirPeriodo] = useState(() => periodoDoMes());
  const [busca, buscar] = useState("");
  const [pagina, paginar] = useState(1);
  const relatorio = useQuery({
    queryKey: ["relatorio-roi", tipo, periodo.de, periodo.ate, busca, pagina],
    enabled: !!tipo, queryFn: () => api.call(api.client.GET("/relatorios/roi", { params: {
      query: { tipo: tipo!, de: periodo.de, ate: periodo.ate, q: busca, page: pagina, per_page: tamanho },
    } })),
  });
  return <section className="mk-page roi-page">
    <header className="mk-cabecalho"><h1>Retorno sobre investimento</h1></header>
    {!tipo ? <p>Você não tem permissão para consultar ROI.</p> : <>
      <nav aria-label="Tipo de investimento" className="mk-actions">
        {permitidas.map((s) => <button key={s.tipo} type="button" className={`btn ${tipo === s.tipo ? "primary" : ""}`}
          aria-pressed={tipo === s.tipo} onClick={() => { definirAba(s.tipo); buscar(""); paginar(1); }}>{s.nome}</button>)}
      </nav>
      <div className="mk-fields">
        <PeriodoPicker valor={periodo} onChange={(p) => { definirPeriodo(p); paginar(1); }} />
        <Field como="div" label={tipo === "compras" ? "Buscar número da compra" : tipo === "promocoes" ? "Buscar produto" : "Buscar campanha"}>
          <ComMicrofone aoTexto={(t) => { buscar(t); paginar(1); }}>
            <Input type="search" aria-label={tipo === "compras" ? "Buscar número da compra" : tipo === "promocoes" ? "Buscar produto" : "Buscar campanha"} value={busca} onChange={(e) => { buscar(e.target.value); paginar(1); }} />
          </ComMicrofone>
        </Field>
      </div>
      {tipo === "promocoes" && <p>Produtos com desconto no período, comparados aos mesmos produtos no período anterior de igual duração.</p>}
      {tipo === "compras" && <p>Compras emitidas no período e receitas de suas unidades vendidas até a data final.</p>}
      {relatorio.isPending && <Spinner />}
      {estadoDaLista(relatorio, relatorio.data?.total === 0) === "erro" && <ErroCarregar q={relatorio} oque="o ROI" />}
      <AvisoAtualizar q={relatorio} />
      {relatorio.data && (relatorio.data.total === 0 ? <Empty title="Nenhum investimento encontrado no período." /> : <>
        <TabelaROI tipo={tipo} linhas={relatorio.data.items ?? []} />
        <Paginacao pagina={pagina} total={relatorio.data.total} tamanho={tamanho} paginar={paginar} />
      </>)}
    </>}
  </section>;
}

function TabelaROI({ tipo, linhas }: { tipo: Tipo; linhas: Linha[] }) {
  const cabecalhos = [secoes.find((s) => s.tipo === tipo)!.nome, "Receita", "Lucro bruto",
    tipo === "promocoes" ? "Desconto" : tipo === "compras" ? "Valor pago" : "Investimento",
    "ROI", ...colunas[tipo]];
  return <table className="mk-block-table roi-table" aria-label="Resultado do ROI">
    <thead><tr>{cabecalhos.map((c) => <th key={c} scope="col">{c}</th>)}</tr></thead>
    <tbody>{linhas.map((l) => {
      const extras = tipo === "campanhas" ? [l.vendas ?? 0, moeda(l.ticket_medio), moeda(l.custo_por_venda)]
        : tipo === "promocoes" ? [moeda(l.lucro_anterior), moeda(l.lucro_extra)]
        : [pct(l.recuperado_pct), moeda(l.restante), l.dias_retorno ?? "—"];
      return <tr key={l.id}>
        <th scope="row">{l.nome}{l.parcial && <small className="roi-parcial" role="note"><br />Custo parcial: sem acesso a todas as lojas</small>}</th>
        {[moeda(l.receita), moeda(l.lucro), moeda(l.investimento), pct(l.roi_pct), ...extras].map((valor, i) =>
          <td key={cabecalhos[i + 1]} data-label={cabecalhos[i + 1]}>{valor}</td>)}
      </tr>;
    })}</tbody>
  </table>;
}
