import { msgErroLeitura } from "../../lib/erro";
import { ehProblema } from "@nitrous/api-client";
import { CaretDown, FileXls, MagnifyingGlass } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { CarregarMais } from "../../ui/ListaCartoes";
import { brl, inteiroDoTexto } from "../../lib/format";
import { Empty, Field, Input, InputInteiro, Modal, Popover, Select, Spinner, ThOrdenavel, Textarea } from "../../ui/ui";
import { ErroApoio } from "../../ui/ErroCarregar";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { OQUE } from "../../lib/nomes-apoio";
import "../estoque/custo-loja.css"; // o diálogo de «Atualizar custo» é o da reavaliação (custo-dialogo)
import {
  chaveCusto as chave,
  diaCusto as dia,
  numCusto as num,
  SELO_CUSTO as SELO,
  useCustosCompras,
  type AcaoCusto,
  type ModoCusto as Modo,
} from "./custosComprasRegras";

// LX-14d: «Custo que subiu» e «Custo defasado» (mesma tela, dois relatórios). «Atualizar custo» usa a reavaliação da OE-21
// (POST /custos-estoque/reavaliacoes/lote): confirmação com motivo, histórico e auditoria; a tela nunca grava o custo direto.

const CustosComprasCelular = lazy(() => import("./celular/CustosComprasCelular"));

export function CustosCompras({ modo }: { modo: Modo }) {
  return <VistaPorModo key={modo} celular={<CustosComprasCelular modo={modo} />} mesa={<CustosComprasMesa modo={modo} />} />;
}

function CustosComprasMesa({ modo }: { modo: Modo }) {
  const s = useCustosCompras(modo);
  const { cfg, baixando, exportacaoNode, marca, lojas, rascunho, setRascunho, ordem, marcados, setMarcados, alvo, abrirAtualizacao, resultado, r, mostrados, podeAtualizar, linhas, aplicar, alternar, atualizaveis, todos, exportar, sair, ordenar } = s;
  const th = (campo: string, rotulo: string) => (
    <ThOrdenavel botaoClassName="btn ghost" ordem={campo === ordem.campo ? ordem.ordem : null} onOrdenar={() => ordenar(campo)}>{rotulo}</ThOrdenavel>
  );

  return <>
    {exportacaoNode}
    {marca(r?.impressao_controlada)}
    <div className="page-head">
      <div><div className="eyebrow"><Link to="/relatorios/$grupo" params={{ grupo: "estoque" }}>Relatórios · Estoque</Link></div><h1>{cfg.titulo}</h1></div>
      <div className="actions rel-noprint">
        {r?.impressao_controlada && <button className="btn" type="button" onClick={sair} disabled={!r.total} data-testid="rel-imprimir">Imprimir</button>}
        <Popover align="right" trigger={({ toggle, ref, open }) => <button ref={ref} className="btn" type="button" onClick={toggle} disabled={baixando || ((!r?.total) && !ehProblema(resultado.error, "aprovacao_necessaria"))} aria-expanded={open}><FileXls className="ic" />Exportar <CaretDown className="ic" /></button>}>
          {(close) => <><button className="it rel-it" onClick={() => { close(); void exportar("xlsx"); }}>Planilha</button>
            <button className="it rel-it" onClick={() => { close(); void exportar("csv"); }}>CSV</button></>}
        </Popover>
        {podeAtualizar && <button className="btn primary" type="button" disabled={marcados.size === 0} onClick={() => abrirAtualizacao([...marcados.values()])} data-testid="custos-atualizar-lote">Atualizar custo ({marcados.size})</button>}
      </div>
    </div>
    <form className="rel-busca rel-inativos-filtros rel-noprint" onSubmit={(e) => { e.preventDefault(); aplicar(); }}>
      <Field label="Loja"><Select value={rascunho.loja_id} onChange={(e) => setRascunho((f) => ({ ...f, loja_id: e.target.value }))} options={[{ value: "todas", label: "Todas as lojas" }, ...(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]} /></Field>
      <Field label={cfg.rotulo}>
        {/* dias_defasado é inteiro na API (strconv.Atoi); alta_minima aceita casas decimais */}
        {cfg.filtro === "dias_defasado"
          ? <InputInteiro min={0} required value={inteiroDoTexto(rascunho[cfg.filtro] ?? "")} onChange={(n) => setRascunho((f) => ({ ...f, [cfg.filtro]: n === null ? "" : String(n) }))} aria-label={cfg.rotulo} data-testid="custos-filtro" />
          : <Input kind="decimal" required value={rascunho[cfg.filtro] ?? ""} onChange={(e) => setRascunho((f) => ({ ...f, [cfg.filtro]: e.target.value }))} aria-label={cfg.rotulo} data-testid="custos-filtro" />}
      </Field>
      <div className="acts"><button type="button" className="btn" onClick={() => { const p = { loja_id: "todas", [cfg.filtro]: cfg.padrao }; setRascunho(p); aplicar(p); }}>Limpar</button><button className="btn primary" type="submit">Gerar relatório</button></div>
    </form>
    <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
    {resultado.isLoading ? <Spinner /> : resultado.isError ? (
      <Empty icon={<MagnifyingGlass className="ic" />} title="Não foi possível carregar o relatório" text={msgErroLeitura(resultado.error, "Tente novamente.")}
        action={<button className="btn" onClick={() => void resultado.refetch()}>Tentar novamente</button>} />
    ) : r && (r.total === 0 ? (
      <Empty icon={<MagnifyingGlass className="ic" />} title="Nada a corrigir" text={cfg.vazio} />
    ) : <>
      <div className="rel-cartoes" data-testid="rel-cartoes">
        {r.cartoes.map((c) => <div key={c.rotulo}><small>{c.rotulo}</small><b>{c.tipo === "dinheiro" ? brl(c.valor) : c.valor}</b>{c.detalhe && <span>{c.detalhe}</span>}</div>)}
      </div>
      <div className="rel-bloco-h"><span>Mostrando {mostrados} de {r.total}</span></div>
      <div className="table-wrap">
        <table aria-label={cfg.titulo} className="rel-tabela rel-custos-tabela" data-testid="rel-tabela">
          <thead><tr>
            {podeAtualizar && <th scope="col"><input type="checkbox" aria-label="Marcar todos os produtos com custo de compra" checked={todos} disabled={atualizaveis.length === 0}
              onChange={() => setMarcados(todos ? new Map() : new Map(atualizaveis.map((a) => [chave(a), a])))} /></th>}
            {th("produto", "Produto")}{th("situacao", "Situação")}{th("custo_registrado", "Custo registrado")}{th("custo_compra", "Última compra")}
            {modo === "subiu" ? th("impacto_orcamentos", "Orçamentos abertos") : th("dias", "Sem atualização")}
            {modo === "subiu" && <th scope="col">Tabelas de preço</th>}
            {podeAtualizar && <th scope="col">Ações</th>}
          </tr></thead>
          <tbody>{linhas.map(({ v, acao, foto }, i) => <tr key={acao ? chave(acao) : i}>
            {podeAtualizar && <td data-label="Marcar">{acao?.pode_atualizar && <input type="checkbox" aria-label={`Marcar ${v("produto")}`} checked={marcados.has(chave(acao))} onChange={() => alternar(acao)} />}</td>}
            <td data-label="Produto"><CelulaProduto foto={foto}><strong>{v("produto")}</strong><small>{v("codigo")} · {v("loja")}</small></CelulaProduto></td>
            <td data-label="Situação"><span className={`status ${SELO[v("situacao")] ?? "s-draft"}`}>{v("situacao")}</span></td>
            <td data-label="Custo registrado">{brl(v("custo_registrado"))}</td>
            <td data-label="Última compra">{v("custo_compra") ? <span>{brl(v("custo_compra"))}{v("alta_pct") && <small>{Number(v("alta_pct")) > 0 ? "+" : ""}{num(v("alta_pct"))}% · {dia(v("ultima_compra"))} · compra nº {v("compra")}</small>}</span> : <small>Sem compra</small>}</td>
            {modo === "subiu"
              ? <td data-label="Orçamentos abertos">{Number(v("orcamentos")) > 0
                ? <span>{v("orcamentos")} · +{brl(v("impacto_orcamentos"))}<small>margem {num(v("margem_orcamentos"), 1)}% para {num(v("margem_orcamentos_nova"), 1)}%</small></span> : <small>Nenhum</small>}</td>
              : <td data-label="Sem atualização">{v("situacao") === "Sem custo" ? <small>Custo zerado</small> : <span>{v("dias")} dias<small>houve compra depois</small></span>}</td>}
            {modo === "subiu" && <td data-label="Tabelas de preço">{v("margem_tabela_nova") ? <span>{Number(v("tabelas_abaixo")) > 0 ? `${v("tabelas_abaixo")} abaixo do custo` : "Acima do custo"}<small>pior margem {num(v("margem_tabela_nova"), 1)}%</small></span> : <small>Sem tabela</small>}</td>}
            {podeAtualizar && <td data-label="Ações">{acao?.pode_atualizar && <button type="button" className="btn" onClick={() => abrirAtualizacao([acao])} data-testid="custos-atualizar">Atualizar custo</button>}</td>}
          </tr>)}</tbody>
        </table>
      </div>
      <CarregarMais lista={resultado} carregados={mostrados} />
    </>)}
    {alvo && <AtualizarCusto s={s} alvo={alvo} />}
  </>;
}

/** Confirmação de «Atualizar custo»: mostra o custo de antes e o da última compra e exige o motivo, que vai ao histórico de cada produto. */
function AtualizarCusto({ s, alvo }: { s: ReturnType<typeof useCustosCompras>; alvo: AcaoCusto[] }) {
  const { motivo, setMotivo, tentou, salvando, fotos } = s;
  const onClose = () => s.setAlvo(null);
  return <Modal open onClose={onClose} title={alvo.length === 1 ? "Atualizar custo" : `Atualizar custo de ${alvo.length} produtos`}
    footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn primary" onClick={() => void s.confirmarAtualizacao()} disabled={salvando} data-testid="custos-confirmar">Atualizar</button></>}>
    <div className="custo-dialogo">
      <p className="custo-aviso">O custo médio de cada produto na loja passa a ser o da última compra, a partir de agora. As vendas já realizadas mantêm o custo anterior. A alteração é registrada no histórico de custos.</p>
      <ul className="rel-custos-lista">
        {alvo.map((a) => <li key={chave(a)}><CelulaProduto foto={fotos.get(a.item_id)}><strong>{a.produto}</strong><small>{a.loja}</small></CelulaProduto><span className="num">{brl(a.custo_atual)} → {brl(a.custo_sugerido)}</span></li>)}
      </ul>
      <Field label="Motivo" req error={tentou && !motivo.trim() ? "Informe o motivo." : undefined}>
        <Textarea value={motivo} onChange={(e) => setMotivo(e.target.value)} maxLength={300} rows={2} aria-label="Motivo da atualização" />
      </Field>
    </div>
  </Modal>;
}
