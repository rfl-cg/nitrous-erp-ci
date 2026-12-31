import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl, iniciaisAttrs, plural } from "../../lib/format";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { useCentros } from "../../lib/listas-apoio";
import { n2, numeroAte, parseNum } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { AnelPorcento } from "../../ui/AnelPorcento";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroOpcoes } from "../../ui/ErroCarregar";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { LinkLinha } from "../../ui/LinkLinha";
import { col5Cel, TabelaResponsiva } from "../../ui/ListaCartoes";
import { RodapePaginacao } from "../../ui/Paginacao";
import { Brl, Empty, Field, Input, Modal, Popover, Select, ThAcoes, useToast } from "../../ui/ui";
import { useColunasLista } from "../../ui/useColunasLista";
import { ArrowsLeftRight, CheckCircle, DotsThree, Envelope, Eye, FileArrowUp, Funnel, MagnifyingGlass, PencilSimple, Plus, QrCode, Repeat, ShoppingBag, ShoppingCart, Trash, Wallet, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, useEffect, useState } from "react";
import { FiltroCampoExtra, useCamposExtras } from "../cadastros/FiltroCampoExtra";
import { BotaoAdicionarIA, guardarRascunho } from "./AdicionarIA";
import { AjusteMassaModal, DuplicarModal } from "./AjusteMassa";
import { ClassificacaoLinhas } from "./BaixaClassificacao";
import { EnviarBoletoModal } from "./BoletoEnvio";
import { CampoPlanoConta, CamposConta } from "./CamposConta";
import { contasDoPlano, dataBRd, EntidadeEscolhida, ENTIDADES, FinTabs, ItensImpressao, OQUE, periodoDoMes, PeriodoPicker, ROTA, StatusSelo, TITULO, useFinContas, useFinFormas, useFinPlano, useFinSituacoes, VazioPeriodo, type EntidadeTipo, type Tipo } from "./comum";
import { ItemNotaServico } from "./EmitirNotaServico";
import { BUSCA_VAZIA, CARTOES, COLUNAS_LANC, montarFiltrosApi, useAcoesLancamentosLista, useBaixaLancamento, useEstadoListaLancamentos, useGerarContasFixas, type Busca, type CartaoResumo, type LancBaixa } from "./lancamentos-regras";
import { PixModal } from "./Pix";
import { ComprovanteNaoAnexado } from "./ComprovanteNaoAnexado";

const LancamentosCelular = lazy(() => import("./celular/LancamentosCelular"));

export function LancamentosLista({ tipo }: { tipo: Tipo }) {
  return <VistaPorModo celular={<LancamentosCelular tipo={tipo} />} mesa={<LancamentosListaMesa tipo={tipo} />} />;
}

function LancamentosListaMesa({ tipo }: { tipo: Tipo }) {
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const nav = useNavigate();
  const modo = useModoUI();
  const me = useMe();
  const { ver: verColuna, colunas, menu: menuColunas } = useColunasLista(`fin-${tipo}-colunas`, COLUNAS_LANC(tipo));

  useGerarContasFixas(tipo);
  const st = useEstadoListaLancamentos(tipo);
  const busca = useDebouncedValor(st.q, 250);
  const [avancada, setAvancada] = useState(false);
  const [form, setForm] = useState<Busca>(st.filtro);
  // só o filtro aplicado repõe os campos: recolher o painel não descarta o que foi digitado
  useEffect(() => {
    setForm(st.filtro);
  }, [st.filtro]);
  const [page, setPage] = usePaginaQueReinicia(busca);

  const plano = useFinPlano();
  const centros = useCentros();
  const formas = useFinFormas();
  const contas = useFinContas();
  const situacoes = useFinSituacoes();
  const base = ROTA[tipo] as "/financeiro/contas-a-pagar";
  const camposExtras = useCamposExtras("lancamento", !!st.filtro.campo);

  const consultar = (texto: string | undefined, pg: number, per_page: number, signal?: AbortSignal) =>
    api.call(api.client.GET(base, { params: { query: { ...montarFiltrosApi(st.filtro, st.status, st.periodo, st.doc), q: texto, page: pg, per_page } }, signal }));

  const lista = useQuery({
    queryKey: [tipo, "lista", busca, st.status, st.filtro, st.periodo.de, st.periodo.ate, page, st.doc, registrosPorPagina],
    queryFn: () => consultar(busca || undefined, page, registrosPorPagina),
    placeholderData: keepPreviousData,
  });
  const itens = lista.data?.items ?? [];
  const resumo = lista.data?.resumo;
  const totalNum = parseNum(resumo?.total.valor ?? "0");
  const recarregar = () => {
    qc.invalidateQueries({ queryKey: [tipo] });
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
  };
  const rotulo = tipo === "pagar" ? "pagamento" : "recebimento";

  const acoes = useAcoesLancamentosLista(tipo, recarregar, () => st.setSel([]), false);
  const ajustarEmMassa = () => {
    if (st.sel.length === 0) return toast("Marque na lista os lançamentos a ajustar.");
    st.setAjuste(true);
  };
  const podeAjustar = can(`financeiro.${tipo}.editar`);
  const podeBaixar = can("financeiro.baixar");
  const podeEnviarBoleto = tipo === "receber" && can("financeiro.boletos.editar") && can("financeiro.receber.ver");
  const contasSel = () => itens.filter((c) => st.sel.includes(c.id)).map((c) => ({ id: c.id, numero: c.numero }));
  const aplicar = () => {
    st.setFiltro(form);
    setPage(1);
    setAvancada(false);
  };
  const limpar = () => {
    setForm(BUSCA_VAZIA(tipo));
    st.setFiltro(BUSCA_VAZIA(tipo));
    setPage(1);
  };
  const filtrando = JSON.stringify(st.filtro) !== JSON.stringify(BUSCA_VAZIA(tipo));

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>{TITULO[tipo]}</h1>
        </div>
        <div className="actions">
          {tipo === "pagar" && (
            <Link to="/financeiro/contas-fixas" className="btn">
              <Repeat className="ic" />
              Contas fixas
            </Link>
          )}
          <Popover align="right" trigger={gatilhoMais()}>
            {(close) => (
              <>
                <Link to="/financeiro/transferencia" className="it" onClick={close}>
                  <ArrowsLeftRight className="ic" />
                  Transferir entre contas
                </Link>
                <Link to="/financeiro/conciliacao" search={{ importar: "1" } as never} className="it" onClick={close}>
                  <FileArrowUp className="ic" />
                  Importar extrato
                </Link>
                {can(`financeiro.${tipo}.criar`) && (
                  <Link to={`${ROTA[tipo]}/importar` as "/financeiro/contas-a-pagar/novo"} className="it" onClick={close} data-testid="importar-planilha">
                    <FileArrowUp className="ic" />
                    Importar planilha
                  </Link>
                )}
                {podeAjustar && (
                  <button className="it" onClick={() => (close(), ajustarEmMassa())} data-testid="ajustar-em-massa">
                    <PencilSimple className="ic" />
                    Ajustar em massa
                  </button>
                )}
              </>
            )}
          </Popover>
          {menuColunas}
          <PeriodoPicker valor={st.periodo} onChange={(p) => (st.setPeriodo(p), setPage(1))} proximo />
          {can(`financeiro.${tipo}.criar`) && <BotaoAdicionarIA tipo={tipo} onPronto={(r) => (guardarRascunho(tipo, r), nav({ to: `${ROTA[tipo]}/novo` }))} />}
          {can(`financeiro.${tipo}.criar`) && (
            <Link to={`${ROTA[tipo]}/novo`} className="btn primary" data-testid="novo-lancamento">
              <Plus className="ic" />
              {tipo === "pagar" ? "Nova conta a pagar" : "Nova conta a receber"}
            </Link>
          )}
        </div>
      </div>
      <FinTabs />

      <div className="fin-cards reveal" role="group" aria-label="Resumo do período">
        {CARTOES.map((c) => {
          const dado: CartaoResumo | undefined = resumo?.[c.chave];
          const valor = parseNum(dado?.valor ?? "0");
          const pct = c.chave === "total" ? 100 : totalNum > 0 ? (valor / totalNum) * 100 : 0;
          return (
            <button
              key={c.chave}
              className={`fin-card ${c.cor} ${st.status === c.status && c.status !== "" ? "on" : ""}`}
              onClick={() => (st.setStatus(st.status === c.status ? "" : c.status), setPage(1))}
              data-testid={`cartao-${c.chave}`}
              aria-pressed={st.status === c.status && c.status !== ""}
            >
              <div className="tx">
                <span>{c.titulo(tipo)}</span>
                <b className="num">
                  <Brl v={valor} />
                </b>
                <small>
                  {c.sub(tipo)} · {dado?.quantidade ?? 0}
                </small>
              </div>
              <AnelPorcento pct={pct} className="ring" />
            </button>
          );
        })}
      </div>

      <div className="toolbar reveal">
        <CampoBusca
          valor={st.q}
          aoMudar={st.setQ}
          rotulo="Buscar lançamento"
          data-testid="busca-lancamento"
          placeholder="Descrição, nome, nº ou NF-e"
          sugestoes={{
            buscar: async (t, signal) => (await consultar(t, 1, MAX_SUGESTOES, signal)).items ?? [],
            linha: (l) => ({
              titulo: l.descricao,
              detalhe: [`nº ${l.numero}`, l.entidade_nome, `vencimento ${dataBRd(l.vencimento)}`].filter(Boolean).join(" · "),
              colunas: [{ titulo: "Valor", valor: brl(l.valor) }],
            }),
            abrir: (l) => nav({ to: `${ROTA[tipo]}/$id`, params: { id: l.id } }),
          }}
        />
        <button className={`chip ${filtrando ? "on" : ""}`} onClick={() => setAvancada(!avancada)} aria-expanded={avancada}>
          <Funnel className="ic" />
          Busca avançada
        </button>
        {st.doc && (
          <button className="chip on" onClick={() => (st.setDoc(null), st.setPeriodo(periodoDoMes()), setPage(1))} data-testid="filtro-origem">
            <X className="ic" />
            Só as contas {{ venda: "da venda", compra: "da compra", devolucao: "da devolução", devolucao_compra: "da devolução ao fornecedor" }[st.doc.origem] ?? "do documento"}
          </button>
        )}
        {(filtrando || st.status) && (
          <button className="chip" onClick={() => (limpar(), st.setStatus(""))}>
            <X className="ic" />
            Limpar filtros
          </button>
        )}
      </div>

      {avancada && (
        <div className="fin-busca reveal">
          <ErroApoio consultas={[[plano, OQUE.plano], [situacoes, OQUE.situacoes], [contas, OQUE.contas], [centros, OQUE.centros], [formas, OQUE.formas], [camposExtras, "os campos personalizados"]]} />
          <div className="fgrid g4">
            <Field label="Código">
              <Input inputMode="numeric" value={form.numero} onChange={(e) => setForm({ ...form, numero: e.target.value })} />
            </Field>
            <Field label="Descrição" span={2}>
              <Input value={form.descricao} onChange={(e) => setForm({ ...form, descricao: e.target.value })} />
            </Field>
            <CampoPlanoConta valor={form} onChange={setForm} contas={contasDoPlano(plano.data, tipo)} />
            <Field label="Entidade">
              <Select value={form.entidadeTipo} onChange={(e) => setForm({ ...form, entidadeTipo: e.target.value as EntidadeTipo, entidadeId: "", entidadeNome: "" })} options={ENTIDADES} />
            </Field>
            <Field como="grupo" label={ENTIDADES.find((x) => x.value === form.entidadeTipo)?.label ?? "Pessoa"} span={2}>
              <EntidadeEscolhida
                tipo={form.entidadeTipo}
                escolhida={form.entidadeId ? { nome: form.entidadeNome } : null}
                onPick={(p) => setForm({ ...form, entidadeId: p.id, entidadeNome: p.nome })}
                onLimpar={() => setForm({ ...form, entidadeId: "", entidadeNome: "" })}
                rotulo="Limpar"
              />
            </Field>
            <CamposConta
              valor={form}
              onChange={setForm}
              situacoes={(situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))}
              contas={contas.data?.items ?? []}
              centros={centros.data ?? []}
              formas={formas.data ?? []}
              rotuloForma={tipo === "pagar" ? "Forma de pagamento" : "Forma de recebimento"}
              nfse={tipo === "receber"}
            />
            {(me.data?.lojas.length ?? 0) > 1 && (
              <Field label="Loja">
                <Select
                  value={form.loja}
                  onChange={(e) => setForm({ ...form, loja: e.target.value })}
                  options={[
                    { value: "", label: me.data?.loja_atual?.nome ?? "Loja atual" },
                    ...(me.data?.lojas ?? []).filter((l) => l.id !== me.data?.loja_atual?.id).map((l) => ({ value: l.id, label: l.nome })),
                    { value: "todas", label: "Todas as lojas" },
                  ]}
                  aria-label="Loja"
                  data-testid="filtro-loja"
                />
              </Field>
            )}
            <FiltroCampoExtra entidade="lancamento" todos ligado={avancada} valor={form.campo} onChange={(campo) => setForm({ ...form, campo })} />
          </div>
          <div className="acts">
            <button className="btn ghost" onClick={limpar}>
              Limpar
            </button>
            <button className="btn primary" onClick={aplicar}>
              Buscar
            </button>
          </div>
        </div>
      )}

      {st.sel.length > 0 && modo !== "celular" && (
        <div className="fin-sel reveal" role="status">
          <b>{st.sel.length}</b> {plural(st.sel.length, "selecionado", "selecionados")}
          <div className="btns">
            {podeBaixar && (
              <button className="btn" onClick={() => void acoes.baixarLote(st.sel)} data-testid="baixar-lote">
                <CheckCircle className="ic" />
                Baixar
              </button>
            )}
            {podeAjustar && (
              <button className="btn" onClick={ajustarEmMassa} data-testid="ajustar-lote">
                <PencilSimple className="ic" />
                Ajustar
              </button>
            )}
            {podeEnviarBoleto && (
              <button className="btn" onClick={() => st.setBoletoEnvio(contasSel())} data-testid="enviar-boleto-lote">
                <Envelope className="ic" />
                Enviar boleto
              </button>
            )}
            {can(`financeiro.${tipo}.excluir`) && (
              <button className="btn danger" onClick={() => void acoes.excluir(st.sel)}>
                <Trash className="ic" />
                Excluir
              </button>
            )}
            <button className="btn ghost" onClick={() => st.setSel([])}>
              Limpar seleção
            </button>
          </div>
        </div>
      )}

      <AvisoAtualizar q={lista} />

      <CorpoDaLista
        q={lista}
        oque="os lançamentos"
        vazio={
          itens.length === 0 ? (
            st.status || filtrando || busca ? (
              <Empty icon={<MagnifyingGlass className="ic" />} title="Nada encontrado" text="Altere os filtros ou o período para ver outros lançamentos." />
            ) : (
              <VazioPeriodo
                periodo={st.periodo}
                ultimoEm={lista.data?.ultimo_em}
                oque={rotulo}
                artigo="o"
                onVer={st.setPeriodo}
                icon={<Wallet className="ic" />}
                acao={
                  can(`financeiro.${tipo}.criar`) && (
                    <Link to={`${ROTA[tipo]}/novo`} className="btn primary">
                      <Plus className="ic" />
                      {tipo === "pagar" ? "Nova conta a pagar" : "Nova conta a receber"}
                    </Link>
                  )
                }
              />
            )
          ) : null
        }
      >
        <>
          <TabelaResponsiva
            rotulo={TITULO[tipo]}
            className="table-wrap reveal"
            reiniciar={`${tipo}${busca}${st.status}${page}`}
            colunas={colunas}
            lote={{
              quantidade: st.sel.length,
              limpar: () => st.setSel([]),
              acoes:
                podeBaixar || podeAjustar || podeEnviarBoleto || can(`financeiro.${tipo}.excluir`) ? (
                  <Popover align="right" trigger={gatilhoMais({ rotulo: "Ações", testid: "lote-acoes", classe: "btn" })}>
                    {(close) => (
                      <>
                        {podeBaixar && (
                          <button className="it" onClick={() => (close(), void acoes.baixarLote(st.sel))} data-testid="baixar-lote">
                            <CheckCircle className="ic" />
                            Baixar
                          </button>
                        )}
                        {podeAjustar && (
                          <button className="it" onClick={() => (close(), ajustarEmMassa())} data-testid="ajustar-lote">
                            <PencilSimple className="ic" />
                            Ajustar em massa
                          </button>
                        )}
                        {podeEnviarBoleto && (
                          <button className="it" onClick={() => (close(), st.setBoletoEnvio(contasSel()))} data-testid="enviar-boleto-lote">
                            <Envelope className="ic" />
                            Enviar boleto
                          </button>
                        )}
                        {can(`financeiro.${tipo}.excluir`) && (
                          <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), void acoes.excluir(st.sel))}>
                            <Trash className="ic" />
                            Excluir
                          </button>
                        )}
                      </>
                    )}
                  </Popover>
                ) : null,
            }}
          >
            <table>
              <thead>
                <tr>
                  <th style={{ width: 36 }}>
                    <input type="checkbox" aria-label="Selecionar todos" checked={st.sel.length === itens.length && itens.length > 0} onChange={(e) => st.setSel(e.target.checked ? itens.map((c) => c.id) : [])} />
                  </th>
                  {verColuna("numero") && <th>Nº</th>}
                  {verColuna("descricao") && <th>Descrição</th>}
                  {verColuna("entidade") && <th>{tipo === "pagar" ? "Fornecedor" : "Cliente"}</th>}
                  {verColuna("plano") && <th>Plano de contas</th>}
                  {verColuna("forma") && <th className={col5Cel(4)}>Pagamento</th>}
                  {verColuna("data") && <th>Data</th>}
                  {verColuna("competencia") && <th>Competência</th>}
                  {verColuna("compensacao") && <th>Compensação</th>}
                  {verColuna("nfe") && <th>NF-e</th>}
                  {verColuna("situacao") && <th>Situação</th>}
                  {verColuna("valor") && <th className="r">Valor</th>}
                  {verColuna("loja") && <th>Loja</th>}
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((l, k) => (
                  <tr
                    key={l.id}
                    style={{ ["--i" as string]: k }}
                    className={st.sel.includes(l.id) ? "sel" : ""}
                    {...linhaClicavel(() => nav({ to: `${ROTA[tipo]}/$id`, params: { id: l.id } }), { href: `${ROTA[tipo]}/${l.id}` })}
                    data-testid="linha-lancamento"
                  >
                    <td>
                      <input
                        type="checkbox"
                        aria-label={`Selecionar lançamento ${l.numero}`}
                        checked={st.sel.includes(l.id)}
                        onChange={(e) => st.setSel(e.target.checked ? [...st.sel, l.id] : st.sel.filter((x) => x !== l.id))}
                      />
                    </td>
                    {verColuna("numero") && (
                      <td className="mono">
                        <LinkLinha href={`${ROTA[tipo]}/${l.id}`}>{l.numero}</LinkLinha>
                      </td>
                    )}
                    {verColuna("descricao") && (
                      <td>
                        <div className="fin-desc">
                          {l.origem === "venda" && <ShoppingCart className="ic" aria-label="Originado de uma venda" />}
                          {l.origem === "compra" && <ShoppingBag className="ic" aria-label="Originado de uma compra" />}
                          {l.origem === "conta_fixa" && <Repeat className="ic" aria-label="Conta fixa" />}
                          {l.origem === "transferencia" && <ArrowsLeftRight className="ic" aria-label="Transferência" />}
                          <span>
                            {l.descricao}
                            {l.parcelas > 1 && <small> ({l.parcela}/{l.parcelas})</small>}
                          </span>
                        </div>
                      </td>
                    )}
                    {verColuna("entidade") && (
                      <td>
                        {l.entidade_nome ? (
                          <div className="cell-name" {...iniciaisAttrs(l.entidade_nome)}>
                            <b>{l.entidade_nome}</b>
                            {l.entidade_fantasia && l.entidade_fantasia !== l.entidade_nome && <small>{l.entidade_fantasia}</small>}
                          </div>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>
                    )}
                    {verColuna("plano") && <td>{l.plano_conta_nome ? `${l.plano_conta_codigo} ${l.plano_conta_nome}` : <span className="muted">—</span>}</td>}
                    {verColuna("forma") && <td className={col5Cel(4)}>{l.forma_nome}</td>}
                    {verColuna("data") && <td className="num">{dataBRd(l.vencimento)}</td>}
                    {verColuna("competencia") && <td className="num">{dataBRd(l.competencia)}</td>}
                    {verColuna("compensacao") && <td className="num">{l.data_baixa ? dataBRd(l.data_baixa) : <span className="muted">—</span>}</td>}
                    {verColuna("nfe") && <td className="mono">{l.nfe || <span className="muted">—</span>}</td>}
                    {verColuna("situacao") && (
                      <td>
                        <StatusSelo status={l.status} />
                      </td>
                    )}
                    {verColuna("valor") && (
                      <td className="r num">
                        {brl(l.valor)}
                        {l.status === "parcial" || (l.status === "atrasado" && parseNum(l.valor_pago) > 0) ? (
                          <small className="muted" style={{ display: "block" }}>
                            falta {brl(l.saldo)}
                          </small>
                        ) : null}
                      </td>
                    )}
                    {verColuna("loja") && <td>{l.loja_nome || <span className="muted">—</span>}</td>}
                    <td>
                      <div className="row-act">
                        <Link to={`${ROTA[tipo]}/$id`} params={{ id: l.id }} className="icon-btn" aria-label={`Visualizar lançamento ${l.numero}`}>
                          <Eye className="ic" />
                        </Link>
                        {can(`financeiro.${tipo}.editar`) && !l.travado && l.status !== "cancelado" && l.origem !== "transferencia" && (
                          <Link to={`${ROTA[tipo]}/$id/editar`} params={{ id: l.id }} className="icon-btn" aria-label={`Editar lançamento ${l.numero}`}>
                            <PencilSimple className="ic" />
                          </Link>
                        )}
                        <Popover
                          align="right"
                          trigger={({ toggle, ref, open }) => (
                            <button ref={ref} className="icon-btn" onClick={toggle} aria-expanded={open} aria-label={`Mais ações do lançamento ${l.numero}`}>
                              <DotsThree className="ic" />
                            </button>
                          )}
                        >
                          {(close) => (
                            <>
                              {podeBaixar && l.status !== "confirmado" && l.status !== "cancelado" && l.origem !== "transferencia" && (
                                <button className="it" onClick={() => (close(), st.setBaixar(l))}>
                                  <CheckCircle className="ic" />
                                  {tipo === "pagar" ? "Baixar pagamento" : "Baixar recebimento"}
                                </button>
                              )}
                              {tipo === "receber" && can("financeiro.receber.ver") && ["em_aberto", "parcial", "atrasado"].includes(l.status) && (
                                <button className="it" onClick={() => (close(), st.setPix(l))} data-testid="gerar-pix">
                                  <QrCode className="ic" />
                                  Gerar Pix
                                </button>
                              )}
                              {podeEnviarBoleto && ["em_aberto", "parcial", "atrasado"].includes(l.status) && (
                                <button className="it" onClick={() => (close(), st.setBoletoEnvio([{ id: l.id, numero: l.numero }]))} data-testid="enviar-boleto">
                                  <Envelope className="ic" />
                                  Enviar boleto
                                </button>
                              )}
                              {tipo === "receber" && l.status !== "cancelado" && can("fiscal.nfse.ver") && can("fiscal.nfse.emitir") && can("fiscal.nfse.criar") && can("financeiro.receber.ver") && (
                                <ItemNotaServico lancamento={l} close={close} />
                              )}
                              {podeBaixar && parseNum(l.valor_pago) > 0 && l.origem !== "transferencia" && (
                                <button className="it" onClick={() => (close(), void acoes.estornar(l))}>
                                  <X className="ic" />
                                  Cancelar confirmação
                                </button>
                              )}
                              <ItensImpressao tipo={tipo} id={l.id} status={l.status} fechar={close} />
                              {can(`financeiro.${tipo}.criar`) && l.origem !== "nota" && l.origem !== "nfse_recebida" && l.origem !== "venda" && l.origem !== "compra" && l.origem !== "transferencia" && (
                                <button className="it" onClick={() => (close(), st.setDup(l))}>
                                  <Plus className="ic" />
                                  Duplicar {rotulo}
                                </button>
                              )}
                              {can(`financeiro.${tipo}.editar`) && l.status !== "cancelado" && parseNum(l.valor_pago) === 0 && l.origem !== "transferencia" && (
                                <button className="it" onClick={() => (close(), void acoes.cancelar(l))}>
                                  <X className="ic" />
                                  Cancelar {rotulo}
                                </button>
                              )}
                              {can(`financeiro.${tipo}.excluir`) && l.origem !== "transferencia" && (
                                <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), void acoes.excluir([l.id]))}>
                                  <Trash className="ic" />
                                  Excluir
                                </button>
                              )}
                            </>
                          )}
                        </Popover>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          <RodapePaginacao pagina={page} total={lista.data?.total ?? 0} tamanho={registrosPorPagina} paginar={setPage} nome="lançamentos" extra={<b className="num">{brl(lista.data?.soma)}</b>} botaoClasse="btn ghost" numero esconder="botoes" />
        </>
      </CorpoDaLista>
      {st.ajuste && <AjusteMassaModal tipo={tipo} ids={st.sel} onClose={() => st.setAjuste(false)} onDone={() => (st.setSel([]), recarregar())} />}
      {st.dup && <DuplicarModal tipo={tipo} lanc={st.dup} onClose={() => st.setDup(null)} onDone={(n) => (st.setDup(null), recarregar(), nav({ to: `${ROTA[tipo]}/$id/editar`, params: { id: n.id } }))} />}
      {st.baixar && <BaixaModal tipo={tipo} lanc={st.baixar} onClose={() => st.setBaixar(null)} onDone={() => (st.setBaixar(null), recarregar())} />}
      {st.boletoEnvio && <EnviarBoletoModal contas={st.boletoEnvio} onClose={() => st.setBoletoEnvio(null)} />}
      {st.pix && <PixModal lancamento={st.pix} onClose={() => st.setPix(null)} onBaixar={podeBaixar ? () => (st.setBaixar(st.pix), st.setPix(null)) : undefined} />}
      {acoes.node}
      {acoes.gerenteLote}
    </>
  );
}

/** Baixa total ou parcial de um lançamento. Valor menor que o saldo = baixa parcial (o resto fica em aberto). */
export function BaixaModal({ tipo, lanc, onClose, onDone }: { tipo: Tipo; lanc: LancBaixa; onClose: () => void; onDone: () => void }) {
  const b = useBaixaLancamento(tipo, lanc, onDone);
  const fechar = () => {
    const gravada = !!b.falhaAnexo;
    b.fechar();
    // baixa já gravada: fechar recarrega a lista e a conta, como o sucesso
    if (gravada) onDone();
    else onClose();
  };
  // o comprovante só chega aqui quando foi escolhido no celular e o aparelho girou: sem arquivo, a janela é a de sempre
  if (b.falhaAnexo && b.comprovante)
    return (
      <Modal
        open
        onClose={fechar}
        title="Comprovante não anexado"
        footer={
          <>
            <button className="btn ghost" onClick={fechar} disabled={b.reenviando} data-testid="baixa-sem-comprovante">
              Fechar sem anexar
            </button>
            <button className="btn primary" onClick={() => void b.reenviarComprovante()} disabled={b.reenviando} data-testid="baixa-reanexar">
              Anexar comprovante novamente
            </button>
          </>
        }
      >
        <ComprovanteNaoAnexado nome={b.comprovante.name} falha={b.falhaAnexo} />
      </Modal>
    );
  return (
    <Modal
      open
      onClose={fechar}
      title={`${tipo === "pagar" ? "Baixar pagamento" : "Baixar recebimento"} nº ${lanc.numero}`}
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={() => void b.salvar()} disabled={b.salvando} data-testid="confirmar-baixa">
            {b.parcial ? "Registrar baixa parcial" : "Confirmar baixa"}
          </button>
        </>
      }
    >
      {b.confirmacao}
      {b.gerenteNode}
      <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>
        {lanc.descricao} · total {brl(lanc.valor)} · saldo em aberto <b className="num">{brl(lanc.saldo)}</b>
      </p>
      {b.erros._ && <div className="note warn">{b.erros._}</div>}
      {b.sugerido && (
        <div className="note" data-testid="baixa-encargos">
          Atraso de {b.sugerido.dias_atraso} {plural(b.sugerido.dias_atraso, "dia", "dias")}: a política da loja sugere multa de {brl(b.sugerido.multa)} e juros de {brl(b.sugerido.juros)}
          {b.sugerido.teto_aplicado ? " (limitado ao teto)" : ""}. Você pode editar os campos Multa e Juros.
        </div>
      )}
      {b.sugDesc && (
        <div className="note" data-testid="baixa-desconto-antecipacao">
          Pagamento antecipado: {tipo === "pagar" ? "pago" : "recebido"} até {dataBRd(b.sugDesc.ate)}, aplica-se o desconto de {numeroAte(Number(b.sugDesc.percentual), 2)} % ({brl(b.sugDesc.desconto)}), e o valor {tipo === "pagar" ? "a pagar" : "a receber"} fica {brl(b.sugDesc.valor_a_pagar)}. Você pode editar o campo Desconto.
        </div>
      )}
      {/* UX-26: sem isto a baixa seguia sem a multa, os juros ou o desconto da política, como se não se aplicassem */}
      <ErroOpcoes q={b.enc} oque="a multa e os juros sugeridos pela política da loja" />
      <ErroOpcoes q={b.descQ} oque="o desconto por antecipação sugerido" />
      <ErroOpcoes q={b.creditoQ} oque="o crédito do cliente" />
      <ErroApoio consultas={[[b.formas, OQUE.formas], [b.contas, OQUE.contas]]} />
      {b.saldoCredito > 0 && (
        <label className="note" style={{ display: "flex", gap: 8, alignItems: "center" }} data-testid="baixa-usar-credito">
          <input
            type="checkbox"
            checked={b.comCredito}
            onChange={(e) => {
              b.setComCredito(e.target.checked);
              if (e.target.checked) b.setF((x) => ({ ...x, valor: n2(Math.min(b.saldo, b.saldoCredito)) }));
            }}
          />
          <span>
            Pagar com o crédito do cliente · saldo <b className="num">{brl(b.saldoCredito)}</b>. A baixa quita a conta sem movimentar o caixa (o valor já foi registrado no adiantamento).
          </span>
        </label>
      )}
      <div className="fgrid g2">
        <Field label={`Data do ${b.rot.toLowerCase()}`} req error={b.erros.data}>
          <Input type="date" value={b.f.data} onChange={(e) => b.set("data", e.target.value)} />
        </Field>
        <Field label="Valor para quitação" req error={b.erros.valor} hint={b.parcial ? `Baixa parcial: ficam ${brl(b.restante)} em aberto` : undefined}>
          <Input inputMode="decimal" value={b.f.valor} onChange={(e) => b.set("valor", e.target.value)} data-testid="baixa-valor" />
        </Field>
        {!b.comCredito && (
          <>
            <Field label="Juros" error={b.erros.juros}>
              <Input inputMode="decimal" value={b.f.juros} onChange={(e) => ((b.tocouEncargos.current = true), b.set("juros", e.target.value))} placeholder="0,00" />
            </Field>
            <Field label="Multa" error={b.erros.multa}>
              <Input inputMode="decimal" value={b.f.multa} onChange={(e) => ((b.tocouEncargos.current = true), b.set("multa", e.target.value))} placeholder="0,00" />
            </Field>
            <Field label="Desconto" error={b.erros.desconto}>
              <Input inputMode="decimal" value={b.f.desconto} onChange={(e) => ((b.tocouDesconto.current = true), b.set("desconto", e.target.value))} placeholder="0,00" data-testid="baixa-desconto" />
            </Field>
            <Field label="Tarifa bancária" error={b.erros.tarifa}>
              <Input inputMode="decimal" value={b.f.tarifa} onChange={(e) => b.set("tarifa", e.target.value)} placeholder="0,00" data-testid="baixa-tarifa" />
            </Field>
            <Field label="Forma" hint={`Vazio = ${lanc.forma_nome}`} error={b.erros.forma_pagamento_id}>
              <Select value={b.f.forma} onChange={(e) => b.set("forma", e.target.value)} placeholder="A do lançamento" options={(b.formas.data ?? []).filter((x) => x.ativo).map((x) => ({ value: x.id, label: x.nome }))} />
            </Field>
            <Field label="Conta bancária" error={b.erros.conta_bancaria_id}>
              <Select value={b.f.conta} onChange={(e) => b.set("conta", e.target.value)} placeholder="A do lançamento" options={(b.contas.data?.items ?? []).filter((x) => x.ativo).map((x) => ({ value: x.id, label: x.nome }))} />
            </Field>
            {tipo === "receber" && !!lanc.pessoa_id && (
              <Field label="Recebido a mais" hint="Convertido em crédito do cliente (não é receita)" error={b.erros.excedente}>
                <Input inputMode="decimal" value={b.f.excedente} onChange={(e) => b.set("excedente", e.target.value)} placeholder="0,00" data-testid="baixa-excedente" />
              </Field>
            )}
          </>
        )}
        <Field label="Observação" span={2}>
          <Input value={b.f.obs} onChange={(e) => b.set("obs", e.target.value)} />
        </Field>
      </div>
      {!b.comCredito && <ClassificacaoLinhas tipo={tipo} valores={b.valoresLinhas} valor={b.classif} onChange={b.setClassif} erros={b.erros} />}
      {b.comprovante && (
        <div className="note" style={{ display: "flex", flexWrap: "wrap", gap: 8, alignItems: "center", justifyContent: "space-between", marginTop: 12 }} data-testid="baixa-comprovante">
          <span style={{ minWidth: 0, overflowWrap: "anywhere" }}>Comprovante: {b.comprovante.name}. Será enviado junto com a baixa.</span>
          <button type="button" className="btn" onClick={() => b.setComprovante(null)}>
            Remover comprovante
          </button>
        </div>
      )}
    </Modal>
  );
}
