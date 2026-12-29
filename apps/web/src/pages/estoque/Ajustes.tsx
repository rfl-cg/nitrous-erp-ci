import { comUnidade, LinhaProduto } from "../../ui/LinhaProduto";
import { useFormatosGerais } from "../../lib/gerais";
import { RodapePaginacao } from "../../ui/Paginacao";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ArrowLeft, CalendarBlank, DownloadSimple, Plus, Trash, UploadSimple, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, useRef } from "react";
import { brl, dataHoraBR } from "../../lib/format";
import { useSaidaSegura } from "../../lib/saida-segura";
import { api, useCan, useMe } from "../../lib/session";
import { useEstadoDaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { Drawer, Field, Modal, Popover, Select, Input } from "../../ui/ui";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { ChipFiltro } from "../../ui/ChipFiltro";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { BuscaItem, EstoqueTabs, periodoDoMes, PeriodoPicker, TabelaQtd, VazioPeriodo } from "./comum";
import { useAjusteForm, useAjustesLista } from "./ajustesRegras";
import { useLojas } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { n2, parseNum } from "../../lib/numeros";
import { useAtalhoSalvar } from "../../lib/atalhos";
import { radiosTeclado } from "../../ui/useAbasTeclado";

const TIPO: Record<string, { l: string; c: string }> = { entrada: { l: "Entrada", c: "s-ok" }, saida: { l: "Saída", c: "s-cancel" }, zerar: { l: "Estoque zerado", c: "s-wait" } };

const AjustesCelular = lazy(() => import("./celular/AjustesCelular"));
const AjusteFormCelular = lazy(() => import("./celular/AjusteFormCelular"));

export function AjustesLista() {
  return <VistaPorModo celular={<AjustesCelular />} mesa={<AjustesListaDeMesa />} />;
}

function AjustesListaDeMesa() {
  const fmt = useFormatosGerais();
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const me = useMe();
  const lojas = useLojas();
  const { periodo, setPeriodo, lojaId, setLojaId, tipo, setTipo, aberto, setAberto, zerar, setZerar, obsZerar, setObsZerar, loja, det, falhaDetalhe, fazerZerar } = useAjustesLista({ periodo: periodoDoMes, loja: () => "", tipo: () => "", aberto: () => null });
  const [page, setPage] = useEstadoDaTela("ajustes:pagina", 1);
  const q = useQuery({
    queryKey: ["ajustes", loja, tipo, periodo.de, periodo.ate, page, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/ajustes-estoque", { params: { query: { loja_id: loja, tipo: (tipo || undefined) as "entrada", de: periodo.de || undefined, ate: periodo.ate || undefined, page, per_page: registrosPorPagina } } })),
    placeholderData: keepPreviousData,
    enabled: !!loja,
  });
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
        {falhaDetalhe && <ErroCarregar q={det} oque="o ajuste" />}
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
            <button className="btn danger" onClick={() => void fazerZerar()} data-testid="confirmar-zerar">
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
  return <VistaPorModo celular={<AjusteFormCelular />} mesa={<AjusteFormDeMesa />} />;
}

function AjusteFormDeMesa() {
  const liberar = useRef<() => void>(() => {});
  const { me, confirmNode: node, tocou, setTocou, tipo, trocarTipo, linhas, setLinhas, frete, setFrete, obs, setObs, motivo, setMotivo, erros, motivos, num, adicionar, total, salvar, salvando } = useAjusteForm("", () => liberar.current());
  const saida = useSaidaSegura(tocou);
  liberar.current = saida.liberar;
  useAtalhoSalvar(() => void salvar());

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
          <button className="btn primary" onClick={() => void salvar()} disabled={salvando || linhas.length === 0} data-testid="salvar-ajuste">
            {salvando ? "Salvando…" : "Salvar ajuste"} <span className="kbd">Ctrl S</span>
          </button>
        </div>
      </div>
      {node}
    </section>
  );
}
