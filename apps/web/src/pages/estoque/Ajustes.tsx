import { comUnidade, LinhaProduto } from "../../ui/LinhaProduto";
import { useFormatosGerais } from "../../lib/gerais";
import { msgFixa, msgErroSimples, msgCampos } from "../../lib/erro";
import { RodapePaginacao } from "../../ui/Paginacao";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { useSaidaSegura } from "../../lib/saida-segura";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ApiError } from "@nitrous/api-client";
import { ArrowLeft, CalendarBlank, DownloadSimple, Plus, Trash, UploadSimple, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useState } from "react";
import { brl, dataHoraBR, plural } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { Drawer, Field, Modal, Popover, Select, Spinner, useConfirm, useToast, Input } from "../../ui/ui";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { ChipFiltro } from "../../ui/ChipFiltro";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes, erroDoDetalhe } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { BuscaItem, custoDoItem, EstoqueTabs, periodoDoMes, PeriodoPicker, TabelaQtd, VazioPeriodo, corpoLinhasQtd, type LinhaQtd, type Periodo } from "./comum";
import { useLojas } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { apiNum, n2, parseNum, virgula } from "../../lib/numeros";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { useAtalhoSalvar } from "../../lib/atalhos";
import { radiosTeclado } from "../../ui/useAbasTeclado";

const TIPO: Record<string, { l: string; c: string }> = { entrada: { l: "Entrada", c: "s-ok" }, saida: { l: "Saída", c: "s-cancel" }, zerar: { l: "Estoque zerado", c: "s-wait" } };

const AjustesCelular = lazy(() => import("./celular/AjustesCelular"));
const AjusteFormCelular = lazy(() => import("./celular/AjusteFormCelular"));

export function AjustesLista() {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <AjustesCelular />
    </Suspense>
  ) : (
    <AjustesListaDeMesa />
  );
}

function AjustesListaDeMesa() {
  const fmt = useFormatosGerais();
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const me = useMe();
  const lojas = useLojas();
  const qc = useQueryClient();
  const toast = useToast();
  const [periodo, setPeriodo] = useState<Periodo>(periodoDoMes());
  const [lojaId, setLojaId] = useState("");
  const [tipo, setTipo] = useState("");
  const [page, setPage] = useState(1);
  const [zerar, setZerar] = useState(false);
  const [obsZerar, setObsZerar] = useState("");
  const [aberto, setAberto] = useState<string | null>(null);
  const loja = lojaId || me.data?.loja_atual?.id;
  const q = useQuery({
    queryKey: ["ajustes", loja, tipo, periodo.de, periodo.ate, page, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/ajustes-estoque", { params: { query: { loja_id: loja, tipo: (tipo || undefined) as "entrada", de: periodo.de || undefined, ate: periodo.ate || undefined, page, per_page: registrosPorPagina } } })),
    placeholderData: keepPreviousData,
    enabled: !!loja,
  });
  const det = useQuery({ queryKey: ["ajuste", aberto], enabled: !!aberto, queryFn: () => api.call(api.client.GET("/ajustes-estoque/{id}", { params: { path: { id: aberto! } } })) });
  const fazerZerar = async () => {
    try {
      const a = await api.call(api.client.POST("/ajustes-estoque/zerar", { body: { observacoes: obsZerar } }));
      toast(`Ajuste nº ${a.numero} criado · ${a.qtd_itens} ${plural(a.qtd_itens, "produto zerado", "produtos zerados")}`);
      setZerar(false);
      qc.invalidateQueries({ queryKey: ["ajustes"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível zerar agora."), "erro");
    }
  };
  const total = q.data?.total ?? 0;
  // a página volta à 1 ao escolher uma opção, não ao limpar (como sempre foi nesta tela)
  const aplicar = (set: (v: string) => void) => (v: string) => {
    set(v);
    if (v) setPage(1);
  };
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Estoque</div>
          <h1>Ajustes de estoque</h1>
        </div>
        <div className="actions">
          {can("estoque.ajustes.zerar") && (
            <Popover
              align="right"
              trigger={gatilhoMais({ rotulo: "Mais" })}
            >
              {(close) => (
                <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), setZerar(true))}>
                  <Trash className="ic" />
                  Zerar estoque…
                </button>
              )}
            </Popover>
          )}
          <PeriodoPicker valor={periodo} onChange={(p) => (setPeriodo(p), setPage(1))} />
          {can("estoque.ajustes.criar") && (
            <Link to="/estoque/ajustes/novo" className="btn primary" data-testid="novo-ajuste">
              <Plus className="ic" />
              Novo ajuste <span className="kbd">N</span>
            </Link>
          )}
        </div>
      </div>
      <EstoqueTabs />
      <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
      <div className="toolbar reveal">
        {(lojas.data ?? []).length > 1 && <ChipFiltro rotulo="Loja" valor={lojaId} opcoes={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aoEscolher={aplicar(setLojaId)} />}
        <ChipFiltro rotulo="Movimentação" valor={tipo} opcoes={[{ value: "entrada", label: "Entrada" }, { value: "saida", label: "Saída" }, { value: "zerar", label: "Estoque zerado" }]} aoEscolher={aplicar(setTipo)} />
      </div>
      <AvisoAtualizar q={q} />
      <CorpoDaLista
        q={q}
        oque="os ajustes"
        vazio={total === 0 ? (
          <VazioPeriodo
            periodo={periodo}
            ultimoEm={q.data?.ultimo_em}
            oque="ajuste de estoque"
            artigo="o"
            onVer={setPeriodo}
            icon={<CalendarBlank className="ic" />}
            acao={
              can("estoque.ajustes.criar") && (
                <Link to="/estoque/ajustes/novo" className="btn primary">
                  <Plus className="ic" />
                  Novo ajuste de estoque
                </Link>
              )
            }
          />
        ) : null}
      >
        <TabelaResponsiva rotulo="Ajustes de estoque" className="table-wrap reveal" colunas={[{ id: "0", label: "Nº", prioridade: 1 }, { id: "1", label: "Data", prioridade: 2 }, { id: "2", label: "Movimentação", prioridade: 1 }, { id: "3", label: "Itens", prioridade: 2 }, { id: "4", label: "Valor total", prioridade: 1 }, { id: "5", label: "Observações", prioridade: 3 }, { id: "6", label: "Feito por", prioridade: 3 }]}><table>
            <thead>
              <tr>
                <th>Nº</th>
                <th>Data</th>
                <th>Movimentação</th>
                <th>Itens</th>
                <th className="r">Valor total</th>
                <th>Observações</th>
                <th>Feito por</th>
              </tr>
            </thead>
            <tbody>
              {q.data?.items.map((a, k) => (
                <tr key={a.id} style={{ ["--i" as string]: k }} {...linhaClicavel(() => setAberto(a.id))}>
                  <td className="mono"><CelulaAbrir aoAbrir={() => setAberto(a.id)}>{a.numero}</CelulaAbrir></td>
                  <td>{dataHoraBR(a.criado_em)}</td>
                  <td>
                    <span className={`status ${TIPO[a.tipo].c}`}>{TIPO[a.tipo].l}</span>
                  </td>
                  <td>
                    {a.qtd_itens} {a.qtd_itens === 1 ? "produto" : "produtos"}
                  </td>
                  <td className="r num">{a.total ? brl(a.total) : "—"}</td>
                  <td className="muted ell">{a.observacoes}</td>
                  <td>{a.feito_por}</td>
                </tr>
              ))}
            </tbody>
          </table></TabelaResponsiva>
      </CorpoDaLista>
      <RodapePaginacao pagina={page} total={total} tamanho={registrosPorPagina} paginar={setPage} nome="ajustes" esconder="tudo" />

      <Drawer open={!!aberto} onClose={() => setAberto(null)} label="Ajuste de estoque">
        {erroDoDetalhe(det) && <ErroCarregar q={det} oque="o ajuste" />}
        {det.data && (
          <>
            <div className="drawer-head">
              <div className="row1">
                <h2>Ajuste nº {det.data.numero}</h2>
                <span className={`status ${TIPO[det.data.tipo].c}`}>{TIPO[det.data.tipo].l}</span>
                <div className="tools">
                  <button className="icon-btn" onClick={() => setAberto(null)} aria-label="Fechar">
                    <X className="ic" />
                  </button>
                </div>
              </div>
              <p>
                {dataHoraBR(det.data.criado_em)} · {det.data.loja_nome} · {det.data.feito_por}
                {det.data.motivo_perda && <span className="pill-t" data-testid="motivo-ajuste"> Perda: {det.data.motivo_perda}</span>}
              </p>
            </div>
            <div className="drawer-body">
              <div className="sec">
                <ul className="lp-lista" aria-label={`Itens do ajuste nº ${det.data.numero}`}>
                  {det.data.itens?.map((it) => (
                    <LinhaProduto
                      key={it.item_id + it.tipo}
                      foto={it.foto_id}
                      nome={it.nome}
                      colunas={[
                        { titulo: it.tipo === "entrada" ? "Entrada" : "Saída", valor: comUnidade(fmt.qtd(it.quantidade), it.unidade) },
                        !!it.custo_unit && { titulo: "Custo", valor: fmt.valorUnit(it.custo_unit) },
                        !!it.subtotal && { titulo: "Total", valor: brl(it.subtotal) },
                      ]}
                    />
                  ))}
                </ul>
              </div>
              <div className="sec">
                <div className="totals">
                  <span>Frete</span>
                  <span className="num">{brl(det.data.frete)}</span>
                  {det.data.total && (
                    <>
                      <span className="t">Total</span>
                      <span className="t num">{brl(det.data.total)}</span>
                    </>
                  )}
                </div>
              </div>
              {det.data.observacoes && (
                <div className="sec">
                  <h3>Observações</h3>
                  <p style={{ margin: 0, whiteSpace: "pre-wrap" }}>{det.data.observacoes}</p>
                </div>
              )}
            </div>
          </>
        )}
      </Drawer>

      <Modal
        open={zerar}
        onClose={() => setZerar(false)}
        title={`Zerar o estoque da ${me.data?.loja_atual?.nome ?? "loja"}?`}
        footer={
          <>
            <button className="btn" onClick={() => setZerar(false)}>
              Cancelar
            </button>
            <button className="btn danger" onClick={fazerZerar} data-testid="confirmar-zerar">
              Zerar estoque
            </button>
          </>
        }
      >
        <p className="muted" style={{ marginTop: 0 }}>
          Cria um ajuste que zera o saldo de todos os produtos desta loja (saída para saldo positivo, entrada para saldo negativo). O registro fica no histórico.
        </p>
        <Field label="Observações">
          <input value={obsZerar} onChange={(e) => setObsZerar(e.target.value)} placeholder="Ex.: início do inventário" />
        </Field>
      </Modal>
    </>
  );
}

export function AjusteForm() {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <AjusteFormCelular />
    </Suspense>
  ) : (
    <AjusteFormDeMesa />
  );
}

function AjusteFormDeMesa() {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const { confirm, node } = useConfirm();
  // ROB-56: sujo = alguém digitou ou escolheu algo (onInput da tela e as ações sem «input»); o ajuste que chega preenchido pelo link da Integridade não conta
  const [tocou, setTocou] = useState(false);
  const saida = useSaidaSegura(tocou);
  const [tipo, setTipo] = useState<"entrada" | "saida">("entrada");
  const [linhas, setLinhas] = useState<LinhaQtd[]>([]);
  const [frete, setFrete] = useState("");
  const [obs, setObs] = useState("");
  const [motivo, setMotivo] = useState("");
  const [correcaoIntegridade, setCorrecaoIntegridade] = useState(false); // EST-03: veio do «Gerar ajuste» da Integridade do estoque
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const intencao = useIntencao();
  const loja = me.data?.loja_atual?.id;
  const motivos = useQuery({ queryKey: ["motivos-perda-estoque"], queryFn: () => api.call(api.client.GET("/motivos-perda-estoque")), retry: false });
  // erro-silencioso: o «nº» no título é só uma prévia; o número sai na gravação e o formulário funciona sem ele
  const num = useQuery({ queryKey: ["numeracao"], queryFn: () => api.call(api.client.GET("/estoque/numeracao")), retry: false });

  const adicionar = async (id: string, qtdInicial = "") => {
    const dup = linhas.findIndex((l) => l.item_id === id);
    if (dup >= 0) {
      setLinhas((ls) => ls.map((l, i) => (i === dup ? { ...l, quantidade: virgula(String((parseNum(l.quantidade) || 0) + 1)), lotes_saida: undefined } : l)));
      return;
    }
    const p = await custoDoItem(id, "ajuste");
    if (p.possui_variacoes) return toast("Selecione a variação do produto (busque pelo nome da variação).", "erro");
    const saldo = p.lojas.find((l) => l.loja_id === loja)?.atual ?? "0";
    setLinhas((ls) => [...ls, { item_id: p.id, foto_id: p.foto_id, nome: p.nome, codigo: p.codigo, unidade: p.unidade_sigla, saldo, quantidade: qtdInicial, custo: p.custo_final ?? "", controla_lote: p.controla_lote, validade_obrigatoria: p.validade_obrigatoria }]);
  };
  useEffect(() => {
    const q = new URLSearchParams(location.search);
    const item = q.get("item");
    // EST-03: «Gerar ajuste» do relatório Integridade do estoque abre este formulário já preenchido; quem confirma é a pessoa
    if (item && q.get("integridade") === "1") setCorrecaoIntegridade(true);
    if (item && q.get("tipo") === "saida") setTipo("saida");
    if (item && q.get("obs")) setObs(q.get("obs")!.slice(0, 2000));
    const qtd = q.get("qtd") ?? "";
    if (item && loja) adicionar(item, /^\d+([.,]\d{1,3})?$/.test(qtd) ? qtd : "").catch((e) => toast(msgFixa(e, "Não foi possível carregar o item do link. Selecione o item na lista."), "erro"));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- lê o link uma vez, quando a loja fica pronta; adicionar e toast não podem repetir a leitura
  }, [loja]);

  const trocarTipo = async (t: "entrada" | "saida") => {
    if (t === tipo) return;
    if (linhas.length && !(await confirm("Alterar o tipo do ajuste?", "A lista de produtos será limpa.", "Alterar e limpar"))) return;
    setTocou(true);
    setTipo(t);
    setMotivo("");
    setLinhas([]);
  };
  const totalItens = linhas.reduce((s, l) => s + (parseNum(l.quantidade) || 0) * (parseNum(l.custo) || 0), 0);
  const total = totalItens + (parseNum(frete) || 0);

  const salvar = async () => {
    setSalvando(true);
    setErros({});
    try {
      const itensCorpo = corpoLinhasQtd(linhas, tipo);
      // OE-09: saída com motivo é uma perda (origem própria no razão); sem motivo segue como ajuste comum
      const a =
        tipo === "saida" && motivo
          ? await api.call(api.client.POST("/ajustes-estoque/perdas", { body: { motivo_id: motivo, observacoes: obs, itens: itensCorpo } }))
          : await (async () => {
              const body = { tipo, frete: apiNum(frete), observacoes: obs, itens: itensCorpo, ...(correcaoIntegridade && !motivo ? { correcao_integridade: true } : {}) };
              return intencao(body, (chave) => api.call(api.client.POST("/ajustes-estoque", { params: { header: cabecalhoIdempotencia(chave) }, body })));
            })();
      qc.invalidateQueries({ queryKey: ["ajustes"] });
      qc.invalidateQueries({ queryKey: ["posicao"] });
      toast(`Ajuste nº ${a.numero} salvo · estoque atualizado`);
      saida.liberar();
      nav({ to: "/estoque/ajustes" });
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro");
      } else toast("Não foi possível salvar agora.", "erro");
    } finally {
      setSalvando(false);
    }
  };
  useAtalhoSalvar(salvar);

  return (
    <section className="view-form" onInput={() => setTocou(true)}>
      {saida.node}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/estoque/ajustes" className="back">
              <ArrowLeft className="ic sm" /> Ajustes de estoque
            </Link>
          </div>
          <h1>
            Novo ajuste {num.data && <span className="pill-t">nº {num.data.ajustes + 1}</span>}
          </h1>
          <div className="sub">{me.data?.loja_atual?.nome}</div>
        </div>
      </div>
      <div className="form-body" style={{ marginTop: 20, maxWidth: 1100 }}>
        <section className="fsec reveal">
          <header>
            <h2>Tipo do ajuste</h2>
            <p>Entrada soma ao estoque da loja; saída retira. Alterar o tipo limpa a lista de produtos.</p>
          </header>
          <div className="type-pick" style={{ gridTemplateColumns: "repeat(2, minmax(0, 1fr))", maxWidth: 560 }} role="radiogroup" aria-label="Movimentação" {...radiosTeclado(linhas.length > 0 || !!motivo)}>
            <button type="button" role="radio" aria-checked={tipo === "entrada"} onClick={() => trocarTipo("entrada")}>
              <DownloadSimple className="ic" />
              <b>Entrada</b>
              <small>Soma ao saldo</small>
            </button>
            <button type="button" role="radio" aria-checked={tipo === "saida"} onClick={() => trocarTipo("saida")}>
              <UploadSimple className="ic" />
              <b>Saída</b>
              <small>Retira do saldo</small>
            </button>
          </div>
          <TabelaQtd nome="Itens do ajuste" lotes={tipo} linhas={linhas} onChange={setLinhas} erros={erros} depois={(l) => (parseNum(l.saldo) || 0) + (tipo === "entrada" ? 1 : -1) * (parseNum(l.quantidade) || 0)} />
          <div className="addrow">
            <BuscaItem tipo="produto" onPick={(s) => (setTocou(true), adicionar(s.id))} />
            <span className="muted" style={{ fontSize: 12 }}>
              Enter adiciona · repetir o produto soma 1
            </span>
          </div>
          {erros.itens && <small className="err">{erros.itens}</small>}
          <div className="divider" />
          <div className="fgrid g4">
            <Field label="Valor do frete" error={erros.frete}>
              <div className="money">
                <i>R$</i>
                <Input className="num" inputMode="decimal" value={frete} onChange={(e) => setFrete(e.target.value)} onBlur={(e) => e.target.value && setFrete(n2(e.target.value))} aria-label="Valor do frete" />
              </div>
            </Field>
            <Field label="Valor total">
              <b className="num" style={{ fontSize: 20, height: 34, display: "flex", alignItems: "center" }} data-testid="total-ajuste">
                {linhas.some((l) => l.custo === "") ? "—" : brl(total)}
              </b>
            </Field>
          </div>
        </section>
        <section className="fsec reveal">
          <header>
            <h2>Observações</h2>
            <p>Motivo do ajuste (inventário, avaria, perda, saldo inicial…).</p>
          </header>
          <textarea rows={3} style={{ width: "100%" }} value={obs} onChange={(e) => setObs(e.target.value)} aria-label="Observações" placeholder="Ex.: contagem de inventário" />
          {tipo === "saida" && <ErroOpcoes q={motivos} oque="os motivos de perda" />}
          {tipo === "saida" && (motivos.data ?? []).length > 0 && (
            <Field label="Motivo da perda (opcional)" error={erros.motivo_id} hint="Selecione para registrar a saída como perda: quebra, vencimento, furto, amostra. O frete não se aplica a perdas.">
              <Select value={motivo} onChange={(e) => setMotivo(e.target.value)} placeholder="Ajuste comum, sem motivo" options={(motivos.data ?? []).map((m) => ({ value: m.id, label: m.nome }))} aria-label="Motivo da perda" />
            </Field>
          )}
        </section>
      </div>
      <div className="savebar" style={{ marginLeft: 0, maxWidth: 1100 }}>
        <span className="muted">{Object.keys(erros).length ? <span style={{ color: "var(--danger)" }}>Confira os campos destacados</span> : "O estoque é atualizado ao salvar"}</span>
        <div className="actions">
          <Link to="/estoque/ajustes" className="btn ghost">
            Cancelar
          </Link>
          <button className="btn primary" onClick={salvar} disabled={salvando || linhas.length === 0} data-testid="salvar-ajuste">
            {salvando ? "Salvando…" : "Salvar ajuste"} <span className="kbd">Ctrl S</span>
          </button>
        </div>
      </div>
      {node}
    </section>
  );
}
