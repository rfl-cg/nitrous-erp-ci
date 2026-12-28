import { msgErroSimples, msgErroLeitura } from "../../lib/erro";
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { ArrowUpRight, ArrowsClockwise, MagnifyingGlass, WhatsappLogo } from "@phosphor-icons/react";
import { useMutation } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useExportacao } from "../../ui/useExportacao";
import { CarregarMais } from "../../ui/ListaCartoes";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { brl } from "../../lib/format";
import { fmtDiaISO as data } from "../../lib/datas";
import { numeroAte } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { AvisoAtualizar, ErroApoio } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { Empty, Field, Modal, Select, Spinner, ThOrdenavel, useToast } from "../../ui/ui";
import { AgendarRetorno } from "../agenda/AgendarRetorno";
import { useFuncionarios, useLojas } from "../../lib/listas-apoio";
import { linkWhatsApp, temWhatsApp } from "../../lib/whatsapp";
import { SelectBusca } from "../../ui/SelectBusca";

// «Parou de comprar» (LX-04): clientes fora do ritmo de compra, com Agendar retorno, WhatsApp e Refazer pedido.

const POR_PAGINA = 25; // tamanho fixo: o relatório pagina também no computador
const PADRAO = { loja_id: "todas", vendedor_id: "", nivel: "" };
const decimal = (valor: string, casas = 1) => numeroAte(Number(valor), casas);
const mensagemWhatsApp = "Olá! Podemos ajudar com o seu próximo pedido?";

export const NIVEIS: Record<string, { rotulo: string; classe: string }> = {
  atencao: { rotulo: "Atenção", classe: "s-vencer" },
  risco: { rotulo: "Risco", classe: "s-atraso" },
  perdido: { rotulo: "Perdido", classe: "s-atraso" },
};

const colunas = [
  { id: "cliente", label: "Cliente" },
  { id: "nivel", label: "Nível" },
  { id: "ultima_compra", label: "Última compra" },
  { id: "ciclo", label: "Ciclo típico" },
  { id: "valor_em_risco", label: "Valor em risco" },
  { id: "acoes", label: "Ações" },
];

type Ordenacao = { campo: string; ordem: "asc" | "desc" };
type Resultado = Schemas["CarteiraResultado"];
type Item = Schemas["CarteiraItem"];
type Recompra = Schemas["RecompraResultado"];

export function CarteiraRisco() {
  const can = useCan();
  const toast = useToast();
  const nav = useNavigate();
  const { node: exportacaoNode, imprimir, marca } = useExportacao();
  const lojas = useLojas();
  const vendedores = useFuncionarios({ enabled: can("cadastros.funcionarios.ver") });
  const [filtros, setFiltros] = useState(PADRAO);
  const [ordem, setOrdem] = useState<Ordenacao>({ campo: "valor_em_risco", ordem: "desc" });
  const [refeita, setRefeita] = useState<Recompra | null>(null);
  const consulta = { ...filtros, sort: ordem.campo as never, order: ordem.ordem, nivel: filtros.nivel as never };
  const resultado = useListaPaginada(["carteira-em-risco", consulta], (page, per_page): Promise<Resultado> => api.call(api.client.GET("/clientes/carteira-em-risco", {
    params: { query: { ...consulta, page, per_page } },
  })), { porPagina: POR_PAGINA, retry: false });
  const refazer = useMutation({
    mutationFn: (vendaId: string) => api.call(api.client.POST("/vendas/{id}/recompra", { params: { path: { id: vendaId } } })),
    onSuccess: (r) => setRefeita(r),
    onError: (e) => toast(msgErroSimples(e, "Não foi possível refazer o pedido."), "erro"),
  });
  const paginas = resultado.paginas;
  const r = paginas[0];
  const itens = paginas.flatMap((p) => p.itens);
  const resumo = r?.resumo;
  // o limite de linhas na tela recusa a página seguinte (PRINT-03): a lista carregada fica, e o «Carregar mais» dá lugar à explicação
  const noLimite = !!r && ehProblema(resultado.error, "aprovacao_necessaria");
  // PRINT-02: a impressão autorizada é a do relatório «carteira-em-risco», onde o nível se chama «situacao»
  const sair = () => {
    const q = new URLSearchParams({ loja_id: filtros.loja_id, ...(filtros.vendedor_id ? { vendedor_id: filtros.vendedor_id } : {}), ...(filtros.nivel ? { situacao: filtros.nivel } : {}) });
    void imprimir(`/relatorios/carteira-em-risco/impressao?${q}`, { pedir: `/relatorios/carteira-em-risco/aprovacao?${q}` });
  };
  const nivelAtivo = (n: string) => setFiltros((f) => ({ ...f, nivel: f.nivel === n ? "" : n }));

  return <>
    {exportacaoNode}
    {marca(r?.impressao_controlada)}
    <div className="page-head">
      <div><div className="eyebrow"><Link to="/relatorios/$grupo" params={{ grupo: "vendas" }}>Relatórios · Vendas</Link></div><h1>Carteira em risco</h1></div>
      {r?.impressao_controlada && <div className="actions rel-noprint"><button className="btn" type="button" onClick={sair} disabled={!r.total} data-testid="rel-imprimir">Imprimir</button></div>}
    </div>
    <form className="rel-busca rel-inativos-filtros rel-noprint" onSubmit={(e) => e.preventDefault()}>
      <Field label="Loja"><Select value={filtros.loja_id} onChange={(e) => setFiltros((f) => ({ ...f, loja_id: e.target.value }))} options={[{ value: "todas", label: "Todas as lojas" }, ...(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]} /></Field>
      <Field label="Vendedor"><SelectBusca value={filtros.vendedor_id} onChange={(e) => setFiltros((f) => ({ ...f, vendedor_id: e.target.value }))} placeholder="Todos" options={(vendedores.data?.items ?? []).map((v) => ({ value: v.id, label: v.nome }))} /></Field>
      <fieldset>
        <legend>Nível</legend>
        <div className="rel-inativos-faixas">
          {Object.entries(NIVEIS).map(([id, n]) => <button type="button" key={id} className="btn" aria-pressed={filtros.nivel === id} onClick={() => nivelAtivo(id)}>{n.rotulo}{resumo ? ` (${resumo[id as "atencao" | "risco" | "perdido"]})` : ""}</button>)}
        </div>
      </fieldset>
    </form>
    <ErroApoio consultas={[[lojas, OQUE.lojas], [vendedores, OQUE.vendedores]]} />
    {resultado.isLoading ? <Spinner /> : resultado.isError && !r ? (
      <Empty icon={<MagnifyingGlass className="ic" />} title="Não foi possível carregar a carteira" text={msgErroLeitura(resultado.error, "Tente novamente.")}
        action={<button className="btn" onClick={() => void resultado.refetch()}>Tentar novamente</button>} />
    ) : r && resumo && (r.total === 0 ? (
      <Empty icon={<MagnifyingGlass className="ic" />} title="Nenhum cliente fora do ritmo" text="Nenhum cliente com ao menos duas compras excedeu 1,5 vez o intervalo habitual neste filtro." />
    ) : <>
      <div className="rel-cartoes" data-testid="rel-cartoes">
        <div><small>Em atenção</small><b>{resumo.atencao}</b><span>1,5 vez o ciclo</span></div>
        <div><small>Em risco</small><b>{resumo.risco}</b><span>2 vezes o ciclo</span></div>
        <div><small>Perdidos</small><b>{resumo.perdido}</b><span>3 vezes o ciclo ou mais de 180 dias</span></div>
        <div><small>Valor em risco</small><b>{brl(resumo.valor_em_risco)}</b><span>Ticket médio multiplicado pelas compras esperadas</span></div>
      </div>
      <div className="rel-bloco-h"><span>Ordenado por {colunas.find((c) => c.id === ordem.campo)?.label.toLowerCase()}</span><span>Mostrando {itens.length} de {r.total}</span></div>
      <div className="table-wrap rel-inativos-wrap">
        <table aria-label="Carteira em risco" className="rel-tabela rel-inativos-tabela" data-testid="carteira-tabela">
          <thead><tr>{colunas.map((c) => <ThOrdenavel key={c.id} botaoClassName="btn ghost" ordenavel={c.id !== "acoes"} ordem={c.id === ordem.campo ? ordem.ordem : null} onOrdenar={() => setOrdem({ campo: c.id, ordem: c.id === ordem.campo && ordem.ordem === "desc" ? "asc" : "desc" })}>{c.label}</ThOrdenavel>)}</tr></thead>
          <tbody>{itens.map((it) => <Linha key={it.cliente_id} it={it} podeRefazer={can("vendas.vendas.criar")} refazendo={refazer.isPending && refazer.variables === it.ultima_venda_id} onRefazer={() => refazer.mutate(it.ultima_venda_id)} />)}</tbody>
        </table>
      </div>
      {noLimite ? <p className="rel-aviso" role="status" data-testid="carteira-limite">{msgErroLeitura(resultado.error, "A tela atingiu o limite de linhas.")}</p> : <>
        <AvisoAtualizar q={resultado} />
        <CarregarMais lista={resultado} carregados={itens.length} />
      </>}
    </>)}
    <Modal open={!!refeita} onClose={() => setRefeita(null)} title="Orçamento criado"
      footer={<><button className="btn" type="button" onClick={() => setRefeita(null)}>Fechar</button>
        <button className="btn primary" type="button" data-testid="abrir-recompra" onClick={() => { if (refeita) void nav({ to: "/orcamentos/$id", params: { id: refeita.pedido.id } }); }}>Abrir o orçamento</button></>}>
      {refeita && <div className="stack" data-testid="recompra-resumo">
        <p>O orçamento (rascunho, sem baixa de estoque) foi criado a partir da última venda, com os preços de hoje{refeita.precos_atualizados ? ` (${refeita.precos_atualizados} ${refeita.precos_atualizados === 1 ? "preço alterado" : "preços alterados"})` : ""}. Total: <b>{brl(refeita.pedido.total)}</b>.</p>
        {refeita.avisos.length > 0 && <div><b>Estoque insuficiente na loja</b><ul>{refeita.avisos.map((a) => <li key={a.item_id}>{a.nome}: pedido {decimal(a.necessario, 3)}, saldo {decimal(a.saldo, 3)}</li>)}</ul></div>}
        {refeita.removidos.length > 0 && <div><b>Não incluídos (não são mais vendidos)</b><ul>{refeita.removidos.map((n) => <li key={n}>{n}</li>)}</ul></div>}
      </div>}
    </Modal>
  </>;
}

function Linha({ it, podeRefazer, refazendo, onRefazer }: { it: Item; podeRefazer: boolean; refazendo: boolean; onRefazer: () => void }) {
  const n = NIVEIS[it.nivel] ?? NIVEIS.atencao;
  return <tr>
    <td data-label="Cliente"><strong>{it.cliente}</strong><small>{[it.loja, it.vendedor].filter(Boolean).join(" · ")}</small></td>
    <td data-label="Nível"><span className={`status ${n.classe}`}>{n.rotulo}</span><small>{decimal(it.razao, 1)} vezes o ciclo</small></td>
    <td data-label="Última compra"><span>{data(it.ultima_compra)}<small>há {it.dias} dias · {it.compras} compras</small></span></td>
    <td data-label="Ciclo típico"><span>A cada {decimal(it.ciclo_dias)} dias<small>Ticket médio {brl(it.ticket)}</small></span></td>
    <td data-label="Valor em risco">{brl(it.valor_em_risco)}</td>
    <td data-label="Ações"><div className="rel-inativos-acoes rel-noprint">
      <AgendarRetorno cliente={{ id: it.cliente_id, nome: it.cliente }} className="btn ghost" rotulo="Agendar retorno" />
      {podeRefazer && <button type="button" className="btn ghost" disabled={refazendo} onClick={onRefazer} data-testid="refazer-pedido"><ArrowsClockwise className="ic" />{refazendo ? "Refazendo…" : "Refazer pedido"}</button>}
      {temWhatsApp(it.celular) ? <a className="btn ghost" href={linkWhatsApp(it.celular, mensagemWhatsApp)} target="_blank" rel="noopener noreferrer"><WhatsappLogo className="ic" />WhatsApp</a> : null}
      <Link className="btn ghost" to="/cadastros/clientes/$id" params={{ id: it.cliente_id }}><ArrowUpRight className="ic" />Abrir cliente</Link>
    </div></td>
  </tr>;
}
