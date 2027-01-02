import { CelulaProduto } from "../../ui/LinhaProduto";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { RodapePaginacao } from "../../ui/Paginacao";
import { TabelaResponsiva, col5Cel } from "../../ui/ListaCartoes";
import { ArrowsLeftRight, DownloadSimple, Package, Plus, Printer, Storefront, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, useState } from "react";
import { brl, dataHoraBR } from "../../lib/format";
import { ultimos30Dias } from "../../lib/datas";
import { api, useCan, useMe } from "../../lib/session";
import { useEstadoDaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { Drawer, Empty, Popover, ThAcoes } from "../../ui/ui";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { useExportacao } from "../../ui/useExportacao";
import { ChipFiltro } from "../../ui/ChipFiltro";
import { FornecedorFiltro } from "../../ui/FornecedorFiltro";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { classeEstoque, nomeGrupo, PERM_VER_CUSTO, useExtras, useGrupos } from "../itens/comum";
import { EstoqueTabs, PeriodoPicker, type Periodo } from "./comum";
import { useLojas } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { useBuscaNoFiltro } from "../../lib/debounce";
import { parseNum, qtd } from "../../lib/numeros";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

const ORIGEM: Record<string, string> = {
  saldo_inicial: "Saldo inicial",
  cadastro: "Cadastro do produto",
  ajuste: "Ajuste",
  contagem: "Contagem",
  estorno_contagem: "Estorno de contagem",
  estorno_migracao: "Importação desfeita",
  zerar: "Estoque zerado",
  transferencia: "Transferência",
  compra: "Compra",
  estorno_compra: "Estorno de compra",
  devolucao_compra: "Devolução ao fornecedor",
  perda: "Perda",
};

/** Entradas e saídas do produto, por loja, com resumo. Usado aqui e na ficha do produto. */
export function MovimentacoesPainel({ itemId, lojaId }: { itemId: string; lojaId?: string }) {
  const [periodo, setPeriodo] = useState<Periodo>(() => ({ ...ultimos30Dias(), rotulo: "Últimos 30 dias" }));
  const q = useQuery({
    queryKey: ["movimentacoes", itemId, lojaId, periodo.de, periodo.ate],
    queryFn: () => api.call(api.client.GET("/produtos/{id}/movimentacoes", { params: { path: { id: itemId }, query: { loja_id: lojaId, de: periodo.de || undefined, ate: periodo.ate || undefined } } })),
  });
  const d = q.data;
  return (
    <div className="mov-painel">
      <div style={{ display: "flex", justifyContent: "flex-end", marginBottom: 12 }}>
        <PeriodoPicker valor={periodo} onChange={setPeriodo} />
      </div>
      <CorpoDaLista
        q={q}
        oque="as movimentações"
        vazio={!d || d.lojas.length === 0 ? <Empty title="Nenhuma movimentação no período" text="Entradas e saídas aparecem aqui com o saldo após cada uma." /> : null}
      >
        {() => d && (
          <>
          <div className="resumo-mov" style={{ marginBottom: 14 }}>
            <div>
              <span>Entradas</span>
              <b className="num">{qtd(d.entradas.quantidade)}</b> {d.entradas.valor != null && <small className="muted">{brl(d.entradas.valor)}</small>}
            </div>
            <div>
              <span>Saídas</span>
              <b className="num">{qtd(d.saidas.quantidade)}</b> {d.saidas.valor != null && <small className="muted">{brl(d.saidas.valor)}</small>}
            </div>
          </div>
          {d.lojas.map((l) => (
            <div className="mov-loja" key={l.loja_id} style={{ marginBottom: 16 }}>
              <h4>
                <Storefront className="ic sm" />
                {l.loja_nome}
                <span className="saldo">
                  Saldo <b className="num">{qtd(l.saldo)}</b>
                </span>
              </h4>
              {l.itens.map((m) => (
                <div className="mov-it" key={m.id} data-testid="movimento">
                  <div>
                    <b>
                      {ORIGEM[m.origem] ?? m.origem}
                      {m.origem_numero ? ` nº ${m.origem_numero}` : ""}
                    </b>
                    <small>
                      {dataHoraBR(m.criado_em)}
                      {m.entidade && ` · ${m.entidade}`}
                      {m.item_nome !== d.item_nome && ` · ${m.item_nome}`}
                    </small>
                    {m.descricao && <small>{m.descricao}</small>}
                  </div>
                  <div className="r">
                    <span className={`status ${m.tipo === "entrada" ? "s-ok" : "s-cancel"}`}>
                      {m.tipo === "entrada" ? "+" : "−"}
                      {qtd(m.quantidade)}
                    </span>
                    <small className="num">
                      saldo {qtd(m.saldo_apos)}{m.custo_unit != null && ` · ${brl(m.custo_unit)}`}
                    </small>
                    {/* o servidor só manda o custo para quem tem a permissão de ver custos */}
                    {m.custo_total != null && <small className="num">custo total {brl(m.custo_total)}</small>}
                  </div>
                </div>
              ))}
            </div>
          ))}
          </>
        )}
      </CorpoDaLista>
    </div>
  );
}

type Filtros = { q: string; loja_id: string; grupo_id: string; ativo: string; situacao_estoque: string; fornecedor_id: string; fornecedor_nome: string; campo_extra_id: string; campo_extra_valor: string };

const MovimentacoesCelular = lazy(() => import("./celular/MovimentacoesCelular"));

export function Movimentacoes() {
  return <VistaPorModo celular={<MovimentacoesCelular />} mesa={<MovimentacoesDeMesa />} />;
}

const SEM_FILTROS = (): Filtros => ({ q: "", loja_id: "", grupo_id: "", ativo: "", situacao_estoque: "", fornecedor_id: "", fornecedor_nome: "", campo_extra_id: "", campo_extra_valor: "" });

/** Filtros da posição de estoque, o texto digitado e o produto aberto: os mesmos no computador e no celular (CEL-12), para
 *  continuarem quando a vista troca (aparelho girado). Quem abre a tela primeiro decide o ponto de partida. */
export function usePosicaoDeEstoque(inicial: () => Filtros = SEM_FILTROS) {
  const me = useMe();
  const [f, setF] = useEstadoDaTela<Filtros>("posicao:filtros", inicial);
  const [q, setQ] = useEstadoDaTela("posicao:q", () => f.q);
  const [aberto, setAberto] = useEstadoDaTela<{ id: string; nome: string } | null>("posicao:aberto", null);
  const lojaId = f.loja_id || me.data?.loja_atual?.id || "";
  return { f, setF, q, setQ, aberto, setAberto, lojaId };
}

/** Os filtros da posição como a API os recebe; `texto` é o da busca já atrasada. */
export const consultaDaPosicao = (f: Filtros, texto: string, lojaId: string) => ({ q: texto || undefined, loja_id: lojaId || undefined, grupo_id: f.grupo_id || undefined, ativo: f.ativo || undefined, situacao_estoque: (f.situacao_estoque || undefined) as "sem_estoque", fornecedor_id: f.fornecedor_id || undefined, campo_extra_id: f.campo_extra_id || undefined, campo_extra_valor: f.campo_extra_valor || undefined });

export function useExportarPosicao(consulta: ReturnType<typeof consultaDaPosicao>) {
  const { baixar, baixando, node } = useExportacao();
  const exportar = () => {
    const qs = new URLSearchParams(Object.entries({ ...consulta, formato: "xlsx" }).filter(([, v]) => v) as [string, string][]).toString();
    return baixar(`/produtos/exportar?${qs}`, { falha: "Não foi possível exportar a posição de estoque." });
  };
  return { exportar, baixando, node };
}

function MovimentacoesDeMesa() {
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const verCustos = can(PERM_VER_CUSTO);
  const lojas = useLojas();
  const grupos = useGrupos();
  const extras = useExtras("produto");
  const { f, setF, q, setQ, aberto, setAberto, lojaId } = usePosicaoDeEstoque();
  const [page, setPage] = useEstadoDaTela("posicao:pagina", 1);
  // o filtro de texto e a página seguem a busca atrasada
  useBuscaNoFiltro(q, setF, setPage);
  const setFiltro = (p: Partial<Filtros>) => (setF((x) => ({ ...x, ...p })), setPage(1));
  const query = consultaDaPosicao(f, f.q, lojaId);
  const { exportar, baixando, node: exportacaoNode } = useExportarPosicao(query);
  const lista = useQuery({
    queryKey: ["posicao", query, page, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/produtos", { params: { query: { ...query, page, per_page: registrosPorPagina, sort: "nome" } } })),
    placeholderData: keepPreviousData,
  });
  // erro-silencioso: só os números dos atalhos de situação; os atalhos filtram sem eles e a lista tem o erro próprio
  const resumo = useQuery({ queryKey: ["posicao-resumo", lojaId], queryFn: () => api.call(api.client.GET("/produtos/resumo", { params: { query: { loja_id: lojaId || undefined } } })) });
  const marca = extras.data?.find((e) => /marca/i.test(e.nome));
  const modelo = extras.data?.find((e) => /modelo/i.test(e.nome));
  const total = lista.data?.total ?? 0;

  const chipTexto = (campo: { id: string; nome: string } | undefined) =>
    campo && (
      <ChipFiltro rotulo={campo.nome} ativo={f.campo_extra_id === campo.id} texto={f.campo_extra_valor}>
        {(close) => (
          <form style={{ padding: 6, width: 240 }} onSubmit={(e) => (e.preventDefault(), setFiltro({ campo_extra_id: campo.id, campo_extra_valor: String(new FormData(e.currentTarget).get("v") ?? "") }), close())}>
            <input name="v" className="mini" style={{ width: "100%" }} placeholder={`${campo.nome} contém…`} aria-label={campo.nome} defaultValue={f.campo_extra_id === campo.id ? f.campo_extra_valor : ""} autoFocus />
          </form>
        )}
      </ChipFiltro>
    );

  return (
    <>
      {exportacaoNode}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Estoque</div>
          <h1>Movimentações</h1>
          <div className="sub">Saldo de cada produto na loja. Clique numa linha para ver as entradas e saídas.</div>
        </div>
        <div className="actions">
          <Popover
            align="right"
            trigger={gatilhoMais({ rotulo: "Mais" })}
          >
            {(close) => (
              <>
                {can("itens.produtos.exportar") && (
                  <button className="it" onClick={() => (close(), exportar())} aria-disabled={baixando || undefined}>
                    <DownloadSimple className="ic" />
                    Exportar posição de estoque
                  </button>
                )}
                <Link to="/itens/etiquetas" className="it" onClick={close}>
                  <Printer className="ic" />
                  Gerar etiquetas
                </Link>
              </>
            )}
          </Popover>
          {can("estoque.transferencias.criar") && (lojas.data ?? []).length > 1 && (
            <Link to="/estoque/transferencias/nova" className="btn">
              <ArrowsLeftRight className="ic" />
              Transferir
            </Link>
          )}
          {can("estoque.ajustes.criar") && (
            <Link to="/estoque/ajustes/novo" className="btn primary">
              <Plus className="ic" />
              Novo ajuste
            </Link>
          )}
        </div>
      </div>
      <EstoqueTabs />
      <ErroApoio consultas={[[lojas, OQUE.lojas], [grupos, OQUE.grupos], [extras, OQUE.extras]]} />

      <div className="quick reveal" role="group" aria-label="Situação do estoque">
        {[
          { v: "", l: "Todos", n: resumo.data?.total },
          { v: "sem_estoque", l: "Zerado ou negativo", n: resumo.data?.sem_estoque, c: "var(--danger)" },
          { v: "com_estoque", l: "Acima de zero", n: resumo.data?.com_estoque, c: "var(--success)" },
          { v: "minimo_alcancado", l: "Mínimo alcançado", n: resumo.data?.minimo_alcancado, c: "var(--warning)" },
          { v: "maximo_alcancado", l: "Máximo alcançado", n: resumo.data?.maximo_alcancado, c: "var(--info)" },
        ].map((s) => (
          <button key={s.v} className={`q ${f.situacao_estoque === s.v ? "on" : ""}`} onClick={() => setFiltro({ situacao_estoque: s.v })}>
            {s.c && <i className="dot" style={{ background: s.c }} />}
            {s.l} <b className="num">{s.n ?? "–"}</b>
          </button>
        ))}
      </div>

      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar produto" data-testid="busca-posicao" placeholder="Nome ou código"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/produtos", { params: { query: { ...query, q: t, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (p) => ({ titulo: p.nome, detalhe: p.codigo, foto: p.foto_id ?? null, colunas: [{ titulo: "Estoque", valor: `${qtd(p.estoque)} ${p.unidade_sigla}` }] }),
            abrir: (p) => setAberto({ id: p.id, nome: p.nome }),
          }}
        />
        {(lojas.data ?? []).length > 0 && <ChipFiltro rotulo="Loja" valor={lojaId} opcoes={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aoEscolher={(v) => setFiltro({ loja_id: v })} alturaMax={320} comTitulo ausente="…" />}
        <ChipFiltro rotulo="Grupo" valor={f.grupo_id} opcoes={(grupos.data ?? []).map((g) => ({ value: g.id, label: nomeGrupo(g) }))} aoEscolher={(v) => setFiltro({ grupo_id: v })} alturaMax={320} comTitulo ausente="…" />
        <ChipFiltro rotulo="Ativo" valor={f.ativo} opcoes={[{ value: "true", label: "Sim" }, { value: "false", label: "Não" }]} aoEscolher={(v) => setFiltro({ ativo: v })} alturaMax={320} comTitulo ausente="…" />
        <FornecedorFiltro valor={f.fornecedor_id} nome={f.fornecedor_nome} aoEscolher={(p) => setFiltro({ fornecedor_id: p.id, fornecedor_nome: p.nome })} aoLimpar={() => setFiltro({ fornecedor_id: "", fornecedor_nome: "" })} />
        {chipTexto(marca)}
        {chipTexto(modelo)}
        {f.campo_extra_id && (
          <button className="btn ghost" onClick={() => setFiltro({ campo_extra_id: "", campo_extra_valor: "" })}>
            <X className="ic" /> Limpar {extras.data?.find((e) => e.id === f.campo_extra_id)?.nome}
          </button>
        )}
      </div>

      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="a posição de estoque"
        vazio={total === 0 ? <Empty icon={<Package className="ic" />} title="Nenhum produto encontrado" text="Altere os filtros ou cadastre produtos em Cadastros › Produtos." /> : null}
      >
        <>
          <TabelaResponsiva rotulo="Movimentações de estoque"
            className="table-wrap reveal"
            colunas={[
              { id: "0", label: "Produto", prioridade: 1 },
              { id: "1", label: "Código", prioridade: 2 },
              { id: "2", label: "Mínimo", prioridade: 3 },
              { id: "3", label: "Máximo", prioridade: 3 },
              { id: "4", label: "Estoque", prioridade: 1 },
              ...(verCustos ? [{ id: "5", label: "Custo em estoque", prioridade: 2 } as const] : []),
              { id: "6", label: "", prioridade: 1, papel: "acoes" },
            ]}
          ><table>
              <thead>
                <tr>
                  <th>Produto</th>
                  <th>Código</th>
                  <th className="r">Mínimo</th>
                  <th className="r">Máximo</th>
                  <th className={col5Cel(4, "r")}>Estoque</th>
                  {verCustos && <th className="r">Custo em estoque</th>}
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {lista.data?.items.map((p, k) => (
                  <tr key={p.id} style={{ ["--i" as string]: k }} {...linhaClicavel(() => setAberto({ id: p.id, nome: p.nome }))} data-testid="linha-posicao">
                    <td>
                      <CelulaProduto foto={p.foto_id}>
                        <div className="cell-name">
                          <CelulaAbrir aoAbrir={() => setAberto({ id: p.id, nome: p.nome })}><b>{p.nome}</b></CelulaAbrir>
                          <small>{p.grupo_nome || "Sem grupo"}</small>
                        </div>
                      </CelulaProduto>
                    </td>
                    <td className="mono muted">{p.codigo}</td>
                    <td className="r num muted">{qtd(p.minimo)}</td>
                    <td className="r num muted">{qtd(p.maximo)}</td>
                    <td className={col5Cel(4, "r num")}>
                      <span className={classeEstoque(p.estoque, p.minimo)}>{qtd(p.estoque)}</span> <small className="muted">{p.unidade_sigla}</small>
                    </td>
                    {verCustos && <td className="r num">{p.custo_final == null ? "—" : brl(Math.max(parseNum(p.estoque), 0) * parseNum(p.custo_final))}</td>}
                    <td>
                      <div className="row-act">
                        <button onClick={() => setAberto({ id: p.id, nome: p.nome })} className="icon-btn" aria-label={`Movimentações de ${p.nome}`} title="Movimentações">
                          <ArrowsLeftRight className="ic" />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table></TabelaResponsiva>
          <RodapePaginacao pagina={page} total={total} tamanho={registrosPorPagina} paginar={setPage} faixa botoes="icones" rotulos={["Anterior", "Próxima"]} />
        </>
      </CorpoDaLista>

      <Drawer open={!!aberto} onClose={() => setAberto(null)} label="Movimentações do produto">
        {aberto && (
          <>
            <div className="drawer-head">
              <div className="row1">
                <h2>{aberto.nome}</h2>
                <div className="tools">
                  <button className="icon-btn" onClick={() => setAberto(null)} aria-label="Fechar">
                    <X className="ic" />
                  </button>
                </div>
              </div>
              <p>Entradas e saídas por loja, com o saldo após cada uma</p>
            </div>
            <div className="drawer-body" style={{ padding: "14px 20px" }}>
              <MovimentacoesPainel itemId={aberto.id} />
            </div>
            <div className="drawer-foot">
              {can("estoque.ajustes.criar") && (
                <Link to="/estoque/ajustes/novo" search={{ item: aberto.id } as never} className="btn">
                  Ajustar
                </Link>
              )}
              <Link to="/itens/produtos/$id" params={{ id: aberto.id }} className="btn">
                Ver produto
              </Link>
            </div>
          </>
        )}
      </Drawer>
    </>
  );
}
