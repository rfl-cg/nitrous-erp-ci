import { msgErroSimples, msgErroLeitura } from "../../lib/erro";
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { CaretDown, FileXls, MagnifyingGlass } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { CarregarMais } from "../../ui/ListaCartoes";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { brl, inteiroDoTexto } from "../../lib/format";
import { fmtDiaISO } from "../../lib/datas";
import { numeroCasas } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { Empty, Field, Input, InputInteiro, Modal, Popover, Select, Spinner, ThOrdenavel, useToast, Textarea } from "../../ui/ui";
import { useExportacao } from "../../ui/useExportacao";
import { ErroApoio } from "../../ui/ErroCarregar";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { OQUE } from "../../lib/nomes-apoio";
import "../estoque/custo-loja.css"; // o diálogo de «Atualizar custo» é o da reavaliação (custo-dialogo)

// LX-14d: «Custo que subiu» e «Custo defasado» (mesma tela, dois relatórios). «Atualizar custo» usa a reavaliação da OE-21
// (POST /custos-estoque/reavaliacoes/lote): confirmação com motivo, histórico e auditoria; a tela nunca grava o custo direto.

type Resultado = Schemas["RelatorioResultado"];
import { useCustoOculto, useLojas } from "../../lib/listas-apoio";
type Acao = NonNullable<Resultado["acoes_custo"]>[number];
type Modo = "subiu" | "defasado";

const COLUNAS = "codigo,produto,loja,situacao,custo_registrado,custo_compra,alta_pct,ultima_compra,compra,dias,orcamentos,impacto_orcamentos,margem_orcamentos,margem_orcamentos_nova,tabelas_abaixo,margem_tabela_nova";
const POR_PAGINA = 25; // tamanho fixo: o relatório pagina também no computador
const CONFIG = {
  subiu: { id: "custo-que-subiu", titulo: "Custo em alta", filtro: "alta_minima", rotulo: "Alta mínima (%)", padrao: "5", ordem: "alta_pct", vazio: "Nenhum produto com a última compra acima do custo cadastrado neste filtro." },
  defasado: { id: "custo-defasado", titulo: "Custo defasado", filtro: "dias_defasado", rotulo: "Sem atualização há (dias)", padrao: "90", ordem: "dias", vazio: "Nenhum produto sem custo ou com custo desatualizado neste filtro." },
} as const;
const num = (v: string, casas = 2) => (v === "" ? "—" : numeroCasas(Number(v), casas));
const dia = (iso: string) => fmtDiaISO(iso, "—");
const chave = (a: Pick<Acao, "item_id" | "loja_id">) => `${a.item_id}:${a.loja_id}`;
const SELO: Record<string, string> = { Subiu: "s-cancel", "Sem custo": "s-wait", Defasado: "s-wait" };

export function CustosCompras({ modo }: { modo: Modo }) {
  const cfg = CONFIG[modo];
  const can = useCan();
  const { baixar, baixando, node: exportacaoNode, imprimir, marca } = useExportacao();
  const qc = useQueryClient();
  const lojas = useLojas();
  const [filtros, setFiltros] = useState({ loja_id: "todas", [cfg.filtro]: cfg.padrao } as Record<string, string>);
  const [rascunho, setRascunho] = useState(filtros);
  const [ordem, setOrdem] = useState<{ campo: string; ordem: "asc" | "desc" }>({ campo: cfg.ordem, ordem: "desc" });
  const [marcados, setMarcados] = useState<Map<string, Acao>>(new Map());
  const [alvo, setAlvo] = useState<Acao[] | null>(null);
  const consulta = { ...filtros, colunas: COLUNAS, sort: ordem.campo, order: ordem.ordem };
  const resultado = useListaPaginada(["relatorios", cfg.id, consulta], (page, per_page): Promise<Resultado> => api.call(api.client.GET("/relatorios/{id}", { params: { path: { id: cfg.id }, query: { ...consulta, page, per_page } as never } })), { porPagina: POR_PAGINA, retry: false });
  const paginas = resultado.paginas;
  const r = paginas[0];
  const mostrados = paginas.reduce((n, p) => n + (p.blocos[0]?.linhas.length ?? 0), 0);
  const custoOculto = useCustoOculto();
  const podeAtualizar = can("estoque.custo.reavaliar") && !custoOculto; // quem não vê o custo não o reavalia
  const linhas = paginas.flatMap((p) => {
    const bloco = p.blocos[0];
    if (!bloco) return [];
    const idx = new Map(bloco.colunas.map((c, i) => [c.id, i]));
    return bloco.linhas.map((l, i) => ({ v: (id: string) => l[idx.get(id) ?? -1] ?? "", acao: p.acoes_custo?.[i], foto: bloco.fotos?.[i] || null }));
  });
  const fotos = new Map(linhas.map((l) => [l.acao?.item_id, l.foto])); // a confirmação mostra o mesmo produto da linha

  const aplicar = (f = rascunho) => { setFiltros(f); setMarcados(new Map()); };
  const alternar = (a: Acao) => setMarcados((m) => { const n = new Map(m); if (n.has(chave(a))) n.delete(chave(a)); else n.set(chave(a), a); return n; });
  const atualizaveis = linhas.flatMap((l) => (l.acao?.pode_atualizar ? [l.acao] : []));
  const todos = atualizaveis.length > 0 && atualizaveis.every((a) => marcados.has(chave(a)));

  const exportar = (formato: "xlsx" | "csv") =>
    baixar(`/relatorios/${cfg.id}/exportar?${new URLSearchParams({ ...filtros, colunas: COLUNAS, formato })}`, { falha: "Não foi possível preparar o arquivo." });
  // PRINT-02: com o controle ligado, o botão da tela é o único caminho autorizado (o Ctrl+P traz só o aviso)
  const sair = () => {
    const q = new URLSearchParams({ ...filtros, colunas: COLUNAS });
    void imprimir(`/relatorios/${cfg.id}/impressao?${q}`, { pedir: `/relatorios/${cfg.id}/aprovacao?${q}` });
  };
  const ordenar = (campo: string) => setOrdem((o) => ({ campo, ordem: o.campo === campo && o.ordem === "desc" ? "asc" : "desc" }));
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
        {podeAtualizar && <button className="btn primary" type="button" disabled={marcados.size === 0} onClick={() => setAlvo([...marcados.values()])} data-testid="custos-atualizar-lote">Atualizar custo ({marcados.size})</button>}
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
            {podeAtualizar && <td data-label="Ações">{acao?.pode_atualizar && <button type="button" className="btn" onClick={() => setAlvo([acao])} data-testid="custos-atualizar">Atualizar custo</button>}</td>}
          </tr>)}</tbody>
        </table>
      </div>
      <CarregarMais lista={resultado} carregados={mostrados} />
    </>)}
    {alvo && <AtualizarCusto alvo={alvo} fotos={fotos} onClose={() => setAlvo(null)} onFeito={() => { setAlvo(null); setMarcados(new Map()); void qc.invalidateQueries({ queryKey: ["relatorios", cfg.id] }); }} />}
  </>;
}

/** Confirmação de «Atualizar custo»: mostra o custo de antes e o da última compra e exige o motivo, que vai ao histórico de cada produto. */
function AtualizarCusto({ alvo, fotos, onClose, onFeito }: { alvo: Acao[]; fotos: Map<string | undefined, string | null>; onClose: () => void; onFeito: () => void }) {
  const toast = useToast();
  const [motivo, setMotivo] = useState("Atualizado pelo custo da última compra");
  const [tentou, setTentou] = useState(false);
  const [salvando, setSalvando] = useState(false);
  const confirmar = async () => {
    setTentou(true);
    if (!motivo.trim()) return;
    setSalvando(true);
    try {
      await api.call(api.client.POST("/custos-estoque/reavaliacoes/lote", { body: { motivo: motivo.trim(), itens: alvo.map((a) => ({ item_id: a.item_id, loja_id: a.loja_id, custo: a.custo_sugerido })) } }));
      toast(alvo.length === 1 ? "Custo atualizado." : `${alvo.length} custos atualizados.`);
      onFeito();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível atualizar agora."), "erro");
    } finally {
      setSalvando(false);
    }
  };
  return <Modal open onClose={onClose} title={alvo.length === 1 ? "Atualizar custo" : `Atualizar custo de ${alvo.length} produtos`}
    footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn primary" onClick={() => void confirmar()} disabled={salvando} data-testid="custos-confirmar">Atualizar</button></>}>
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
