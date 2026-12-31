import { msgErroSimples, msgErroLeitura } from "../../lib/erro";
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { ArrowUpRight, CaretDown, FileXls, MagnifyingGlass, WhatsappLogo } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { CarregarMais } from "../../ui/ListaCartoes";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { brl, inteiroDoTexto, salvarArquivo } from "../../lib/format";
import { fmtDiaISO as data } from "../../lib/datas";
import { api, useCan, usePodeImprimir } from "../../lib/session";
import { ErroApoio } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { Empty, Field, InputInteiro, Popover, Select, Spinner, ThOrdenavel, useToast } from "../../ui/ui";
import { useExportacao } from "../../ui/useExportacao";
import { linkWhatsApp, temWhatsApp } from "../../lib/whatsapp";
import { numeroAte } from "../../lib/numeros";
import { useFuncionarios, useLojas } from "../../lib/listas-apoio";
import { SelectBusca } from "../../ui/SelectBusca";

const ID = "clientes-inativos";
const PADRAO = { dias_inativo: "60", loja_id: "todas", vendedor_id: "", minimo_compras: "2" };
const FAIXAS = ["30", "60", "90"];
const POR_PAGINA = 25; // tamanho fixo: o relatório pagina também no computador
const decimal = (valor: string, casas = 1) => numeroAte(Number(valor), casas);
const totalClientes = (n: number) => `${n} ${n === 1 ? "cliente" : "clientes"}`;
const mensagemWhatsApp = "Olá! Podemos ajudar com o seu próximo pedido?";

const colunas = [
  { id: "cliente", label: "Cliente" },
  { id: "ultima_compra", label: "Última compra" },
  { id: "ticket", label: "Ticket médio" },
  { id: "intervalo", label: "Frequência anterior" },
  { id: "perdido", label: "Receita não realizada" },
  { id: "acoes", label: "Ações" },
];

type Ordenacao = { campo: string; ordem: "asc" | "desc" };
type Resultado = Schemas["RelatorioResultado"];

export function ClientesInativos() {
  const can = useCan();
  const podeImp = usePodeImprimir()("cadastros.clientes");
  const toast = useToast();
  const { baixar, baixando, node: exportacaoNode, imprimir: autorizarImpressao, marca } = useExportacao();
  const lojas = useLojas();
  const vendedores = useFuncionarios({ enabled: can("cadastros.funcionarios.ver") });
  const [filtros, setFiltros] = useState(PADRAO);
  const [rascunho, setRascunho] = useState(PADRAO);
  const [personalizado, setPersonalizado] = useState(false);
  const [ordem, setOrdem] = useState<Ordenacao>({ campo: "ultima_compra", ordem: "asc" });
  const consulta = { ...filtros, sort: ordem.campo, order: ordem.ordem };
  const resultado = useListaPaginada(["relatorios", ID, consulta], (page, per_page): Promise<Resultado> => api.call(api.client.GET("/relatorios/{id}", {
    params: { path: { id: ID }, query: { ...consulta, page, per_page } },
  })), { porPagina: POR_PAGINA, retry: false });
  const paginadas = resultado.paginas;
  const r = paginadas[0];
  const mostrados = paginadas.reduce((n, p) => n + (p.blocos[0]?.linhas.length ?? 0), 0);
  const resumo = r?.inativos;
  const atualizar = (id: keyof typeof PADRAO, valor: string) => setRascunho(f => ({ ...f, [id]: valor }));
  const aplicar = (f = rascunho) => { setFiltros(f); };
  const limpar = () => { setRascunho(PADRAO); setPersonalizado(false); aplicar(PADRAO); };

  const exportar = (formato: "xlsx" | "csv") => baixar(`/relatorios/${ID}/exportar?${new URLSearchParams({ ...consulta, formato })}`, { falha: "Não foi possível preparar o arquivo." });

  // PRINT-02: com motivo, aprovação ou identificação pedidos pela empresa, a impressão é autorizada antes
  const imprimir = () => {
    if (!r?.impressao_controlada) return window.print();
    const params = new URLSearchParams(consulta);
    void autorizarImpressao(`/relatorios/${ID}/impressao?${params}`, { pedir: `/relatorios/${ID}/aprovacao?${params}` });
  };

  /** «Enviar ao vendedor»: compartilha o CSV da lista de visitas pelo `navigator.share` e, sem ele, baixa o arquivo. */
  async function enviarLista() {
    try {
      const params = new URLSearchParams({ ...consulta, formato: "csv", colunas: "cliente,telefone,cidade,loja,vendedor,ultima_compra,ticket,intervalo,perdido,dias,compras" });
      // fica fora do useExportacao: compartilha pelo navigator.share e só cai para salvar (teto em scripts/check-baixar-arquivo.teto.json)
      const { blob } = await api.download(`/relatorios/${ID}/exportar?${params}`);
      const arquivo = new File([blob], "lista-de-visitas.csv", { type: blob.type || "text/csv" });
      if (navigator.canShare?.({ files: [arquivo] })) {
        try {
          await navigator.share({ files: [arquivo], title: "Lista de visitas" });
          return;
        } catch (e) {
          if (e instanceof DOMException && e.name === "AbortError") return;
        }
      }
      salvarArquivo(arquivo, arquivo.name);
      toast("Lista de visitas baixada para compartilhar com o vendedor.");
    } catch (e) {
      if (e instanceof DOMException && e.name === "AbortError") return;
      toast(msgErroSimples(e, "Não foi possível preparar o arquivo."), "erro");
    }
  }

  return <>
    {exportacaoNode}
    {marca(r?.impressao_controlada)}
    <div className="page-head">
      <div><div className="eyebrow"><Link to="/relatorios/$grupo" params={{ grupo: "cadastros" }}>Relatórios · Clientes</Link></div><h1>Clientes inativos</h1></div>
      <div className="actions rel-inativos-acoes rel-noprint">
        <Popover align="right" trigger={({ toggle, ref, open }) => <button ref={ref} className="btn" type="button" onClick={toggle} disabled={baixando || ((!r?.total) && !ehProblema(resultado.error, "aprovacao_necessaria"))} aria-expanded={open}><FileXls className="ic" />Exportar <CaretDown className="ic" /></button>}>
          {(close) => <><button className="it rel-it" aria-disabled={baixando || undefined} onClick={() => { close(); void exportar("xlsx"); }}>Planilha</button>
            <button className="it rel-it" aria-disabled={baixando || undefined} onClick={() => { close(); void exportar("csv"); }}>CSV</button>
            {podeImp && <button className="it rel-it" onClick={() => { close(); if (mostrados < (r?.total ?? 0)) toast(`Imprimindo os ${mostrados} clientes carregados.`); imprimir(); }}>PDF / Imprimir</button>}</>}
        </Popover>
        <button type="button" className="btn" disabled={!r?.total || baixando} onClick={() => void enviarLista()}>Enviar ao vendedor</button>
      </div>
    </div>
    <form className="rel-busca rel-inativos-filtros rel-noprint" onSubmit={e => { e.preventDefault(); aplicar(); }}>
      <fieldset>
        <legend>Sem comprar há</legend>
        <div className="rel-inativos-faixas">
          {FAIXAS.map(d => <button type="button" key={d} className="btn" aria-pressed={!personalizado && rascunho.dias_inativo === d} onClick={() => { setPersonalizado(false); atualizar("dias_inativo", d); }}>{d} dias</button>)}
          <button type="button" className="btn" aria-pressed={personalizado} onClick={() => setPersonalizado(true)}>Personalizado</button>
        </div>
        {personalizado && <Field label="Dias sem comprar"><InputInteiro min={1} max={3650} required value={inteiroDoTexto(rascunho.dias_inativo)} onChange={n => atualizar("dias_inativo", n === null ? "" : String(n))} aria-label="Dias sem comprar" /></Field>}
      </fieldset>
      <Field label="Loja"><Select value={rascunho.loja_id} onChange={e => atualizar("loja_id", e.target.value)} options={[{value:"todas",label:"Todas as lojas"}, ...(lojas.data ?? []).map(l => ({ value: l.id, label: l.nome }))]} /></Field>
      <Field label="Vendedor"><SelectBusca value={rascunho.vendedor_id} onChange={e => atualizar("vendedor_id", e.target.value)} placeholder="Todos" options={(vendedores.data?.items ?? []).map(v => ({ value: v.id, label: v.nome }))} /></Field>
      <Field label="Mínimo de compras" hint={`Nos ${resumo?.meses ?? 12} meses antes da última compra`}><InputInteiro min={1} max={10000} required value={inteiroDoTexto(rascunho.minimo_compras)} onChange={n => atualizar("minimo_compras", n === null ? "" : String(n))} /></Field>
      <div className="acts"><button type="button" className="btn" onClick={limpar}>Limpar</button><button className="btn primary" type="submit">Gerar relatório</button></div>
    </form>
    <ErroApoio consultas={[[lojas, OQUE.lojas], [vendedores, OQUE.vendedores]]} />
    {resultado.isLoading ? <Spinner /> : resultado.isError ? (
      <Empty icon={<MagnifyingGlass className="ic" />} title="Não foi possível carregar o relatório" text={msgErroLeitura(resultado.error, "Tente novamente.")}
        action={<button className="btn" onClick={() => void resultado.refetch()}>Tentar novamente</button>} />
    ) : r && resumo && (r.total === 0 ? (
      <Empty icon={<MagnifyingGlass className="ic" />} title="Nenhum cliente inativo" text={`Nenhum cliente com ${resumo.minimo} ou mais compras passou ao menos ${resumo.dias} dias sem comprar neste filtro.`}
        action={<button className="btn" onClick={() => { const f = { ...filtros, dias_inativo: "30" }; setRascunho(f); setPersonalizado(false); aplicar(f); }}>Exibir com 30 dias</button>} />
    ) : <>
      <div className="rel-cartoes" data-testid="rel-cartoes">
        <div><small>Clientes inativos</small><b>{r.total}</b><span>de {resumo.base} que compravam ({resumo.minimo}+ compras em {resumo.meses} meses)</span></div>
        <div><small>Receita não realizada</small><b>{brl(resumo.perdido)}</b><span>Estimativa: compras esperadas multiplicadas pelo ticket médio</span></div>
        <div><small>Taxa de churn</small><b>{decimal(resumo.taxa)}%</b>{resumo.variacao_pp && <span>{Number(resumo.variacao_pp) > 0 ? "+" : ""}{decimal(resumo.variacao_pp)} p.p. contra os {resumo.dias} dias anteriores</span>}</div>
      </div>
      <div className="rel-bloco-h"><span>Ordenado por {colunas.find(c => c.id === ordem.campo)?.label.toLowerCase()}{ordem.campo === "ultima_compra" && (ordem.ordem === "asc" ? " (mais antiga primeiro)" : " (mais recente primeiro)")}</span><span>Mostrando {mostrados} de {r.total}</span></div>
      <div className="table-wrap rel-inativos-wrap">
        <table aria-label="Clientes inativos" className="rel-tabela rel-inativos-tabela" data-testid="rel-tabela">
          <thead><tr>{colunas.map(c => <ThOrdenavel key={c.id} botaoClassName="btn ghost" ordenavel={c.id !== "acoes"} ordem={c.id === ordem.campo ? ordem.ordem : null} onOrdenar={() => setOrdem({ campo: c.id, ordem: c.id === ordem.campo && ordem.ordem === "asc" ? "desc" : "asc" })}>{c.label}</ThOrdenavel>)}</tr></thead>
          <tbody>{paginadas.flatMap(p => linhasInativos(p, mensagemWhatsApp))}</tbody>
          <tfoot><tr><th scope="row">{totalClientes(r.total)}</th><td /><td>{brl(resumo.ticket)}</td><td /><td>{brl(resumo.perdido)}</td><td /></tr></tfoot>
        </table>
      </div>
      <div className="rel-inativos-total-mobile">{totalClientes(r.total)} · Ticket médio {brl(resumo.ticket)} · Total {brl(resumo.perdido)}</div>
      <CarregarMais lista={resultado} carregados={mostrados} />
    </>)}
  </>;
}

function linhasInativos(r: Resultado, mensagem: string) {
  const bloco = r.blocos[0];
  if (!bloco) return [];
  const indices = new Map(bloco.colunas.map((c, i) => [c.id, i]));
  return bloco.linhas.map((linha, i) => {
    const v = (id: string) => linha[indices.get(id) ?? -1] ?? "";
    const acao = r.acoes_inativos?.[i];
    return <tr key={acao?.cliente_id ?? i}>
      <td data-label="Cliente"><strong>{v("cliente")}</strong><small>{[v("loja"), v("vendedor")].filter(Boolean).join(" · ")}</small></td>
      <td data-label="Última compra"><span>{data(v("ultima_compra"))}<small>há {v("dias")} dias</small></span></td>
      <td data-label="Ticket médio">{brl(v("ticket"))}</td>
      <td data-label="Frequência anterior"><span>{v("intervalo") ? `A cada ${decimal(v("intervalo"))} dias` : "—"}<small>{v("compras")} compras</small></span></td>
      <td data-label="Receita não realizada">{brl(v("perdido"))}</td>
      <td data-label="Ações"><div className="rel-inativos-acoes rel-noprint">
        {acao && <Link className="btn ghost" to="/cadastros/clientes/$id" params={{ id: acao.cliente_id }}><ArrowUpRight className="ic" />Abrir cliente</Link>}
        {acao && temWhatsApp(acao.celular) ? <a className="btn ghost" href={linkWhatsApp(acao.celular, mensagem)} target="_blank" rel="noopener noreferrer"><WhatsappLogo className="ic" />WhatsApp</a>
          : <button className="btn ghost" type="button" disabled>Sem celular</button>}
      </div></td>
    </tr>;
  });
}
