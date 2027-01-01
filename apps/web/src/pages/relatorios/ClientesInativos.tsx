import { msgErroLeitura } from "../../lib/erro";
import { ehProblema } from "@nitrous/api-client";
import { ArrowUpRight, CaretDown, FileXls, MagnifyingGlass, WhatsappLogo } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { CarregarMais } from "../../ui/ListaCartoes";
import { brl, inteiroDoTexto } from "../../lib/format";
import { fmtDiaISO as data } from "../../lib/datas";
import { ErroApoio } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { Empty, Field, InputInteiro, Popover, Select, Spinner, ThOrdenavel } from "../../ui/ui";
import { linkWhatsApp, temWhatsApp } from "../../lib/whatsapp";
import { SelectBusca } from "../../ui/SelectBusca";
import {
  COLUNAS_INATIVOS as colunas,
  decimalInativos as decimal,
  FAIXAS_INATIVOS as FAIXAS,
  MENSAGEM_WHATSAPP_INATIVOS as mensagemWhatsApp,
  totalClientes,
  useClientesInativos,
  type ResultadoInativos as Resultado,
} from "./clientesInativosRegras";

const ClientesInativosCelular = lazy(() => import("./celular/ClientesInativosCelular"));

export function ClientesInativos() {
  return <VistaPorModo celular={<ClientesInativosCelular />} mesa={<ClientesInativosMesa />} />;
}

function ClientesInativosMesa() {
  const { podeImp, toast, baixando, exportacaoNode, marca, lojas, vendedores, filtros, rascunho, setRascunho, personalizado, setPersonalizado, ordem, setOrdem, resultado, paginadas, r, mostrados, resumo, falhou, atualizar, aplicar, limpar, exportar, imprimir, enviarLista } = useClientesInativos();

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
    {resultado.isLoading ? <Spinner /> : falhou ? (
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
