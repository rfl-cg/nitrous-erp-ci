import { msgErroSimples } from "../../lib/erro";
import { useEmbalagens } from "./embalagens";
import { ArrowLeft, BellRinging, ClockCounterClockwise, Package, PencilSimple, Printer, Storefront, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { brl, dataBR, dataHoraBR, contagem, formatarNCM } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { useConfigGerais } from "../../lib/gerais";
import { Brl, Empty, Spinner, Tabs, useConfirm, useToast } from "../../ui/ui";
import { textoExtra } from "../cadastros/FiltroCampoExtra";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio, ErroCarregar, ErroOpcoes, NaoEncontrado, erroDoDetalhe } from "../../ui/ErroCarregar";
import { Mudancas } from "../../ui/Mudancas";
import { ORIGENS, TIPOS, useExtras, useImagem, type TipoItemRota } from "./comum";
import { OQUE } from "../../lib/nomes-apoio";
import { CustoProdutoPainel } from "../estoque/CustoLoja";
import { MovimentacoesPainel } from "../estoque/Movimentacoes";
import { PrecosFornecedor } from "./PrecosFornecedor";
import { AgendarRetorno } from "../agenda/AgendarRetorno";
import { TarefasDaConta } from "../agenda/TarefasDaConta";
import { EsperaModal } from "../estoque/EsperaModal";
import { useLojas } from "../../lib/listas-apoio";
import { n2, parseNum, qtd, virgula } from "../../lib/numeros";

// IT-01: a aba carrega só quando abre
const HistoricoValores = lazy(() => import("./HistoricoValores"));

const acoes: Record<string, string> = {
  criado: "Cadastrado",
  atualizado: "Dados alterados",
  excluido: "Excluído",
  foto_adicionada: "Foto adicionada",
  anexo_removido: "Foto ou anexo removido",
  preco_ajustado: "Preço ajustado em massa",
  "em_massa:ativar": "Ativado em massa",
  "em_massa:inativar": "Inativado em massa",
  "em_massa:trocar_grupo": "Grupo alterado em massa",
};

type Aba = "valores" | "estoque" | "variacoes" | "kit" | "movimentacoes" | "custo" | "fiscal" | "fornecedores" | "detalhes" | "historico";

/** OE-10: as embalagens e os códigos de barras do produto (só leitura; a edição é no cadastro). */
function EmbalagensDaFicha({ id, base }: { id: string; base: string }) {
  const q = useEmbalagens(id);
  const lista = q.data?.embalagens ?? [];
  // sem isto a falha escondia as embalagens, como se o produto não tivesse nenhuma (TD-ERRO-LISTAS-d)
  if (!lista.length) return <ErroOpcoes q={q} oque="as embalagens" />;
  return (
    <div style={{ marginTop: 14 }} data-testid="embalagens-da-ficha">
      <h3 style={{ margin: "0 0 8px", fontSize: 14 }}>Embalagens e códigos de barras</h3>
      <div className="table-wrap">
        <table aria-label="Embalagens e códigos de barras" className="cartoes-cel">
          <thead>
            <tr>
              <th>Embalagem</th>
              <th>Código de barras</th>
              <th className="r">Contém</th>
              <th>Uso</th>
            </tr>
          </thead>
          <tbody>
            {lista.map((e) => (
              <tr key={e.id}>
                <td data-label="Embalagem">
                  {e.nome} <span className="muted">({e.sigla})</span>
                </td>
                <td className="mono" data-label="Código de barras">{e.codigo_barras || "—"}</td>
                <td className="r num" data-label="Contém">
                  {qtd(e.fator)} {base}
                </td>
                <td data-label="Uso">{e.uso === "ambos" ? "Compra e venda" : e.uso === "compra" ? "Compra" : "Venda"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

export function ItemFicha({ rota, id }: { rota: TipoItemRota; id: string }) {
  // erro-silencioso: só decide se a «Localização» aparece; sem a configuração a ficha fica como com a chave desligada
  const gerais = useConfigGerais();
  const cfg = TIPOS[rota];
  const produto = rota === "produtos";
  const can = useCan();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const lojas = useLojas();
  const extras = useExtras(cfg.tipo);
  const { aba: abaPedida } = useSearch({ strict: false }) as { aba?: string };
  const [espera, setEspera] = useState(false); // EST-08: «Avisar quando chegar»
  const [aba, setAba] = useState<Aba>(produto ? (abaPedida === "custo" && can("relatorios.custos.ver") ? "custo" : "valores") : "detalhes");
  const q = useQuery({ queryKey: [rota, "item", id], queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/produtos/{id}", { params: { path: { id } } })) });
  // EST-09: o que saiu de cada loja e ainda está em trânsito (só existe com a transferência em dois passos ligada); sem permissão, a coluna não aparece
  const aCaminho = useQuery({
    queryKey: [rota, "a-caminho", id],
    enabled: aba === "estoque" && produto && can("estoque.transferencias.ver"),
    queryFn: () => api.call(api.client.GET("/transferencias-a-caminho", { params: { query: { item_id: id } } })),
  });
  const caminhoDaLoja = (loja: string) => aCaminho.data?.find((a) => a.loja_id === loja);
  const temCaminho = (aCaminho.data?.length ?? 0) > 0;
  const eventos = useQuery({ queryKey: [rota, "eventos", id], enabled: aba === "historico", queryFn: () => api.call(api.client.GET(`/${rota}/{id}/eventos` as "/produtos/{id}/eventos", { params: { path: { id } } })) });
  const d = q.data;
  const foto = useImagem(d?.fotos?.[0]?.id);

  if (q.isLoading) return <Spinner />;
  if (erroDoDetalhe(q)) return <ErroCarregar q={q} oque={`o ${cfg.nome}`} />;
  if (!d) return <NaoEncontrado titulo={`${cfg.titulo.slice(0, -1)} não encontrado`} voltar={`/itens/${rota}`} />;

  const excluir = async () => {
    if (!(await confirm(`Excluir ${d.nome}?`, "O item deixa de aparecer nas listas, buscas e vendas. O histórico permanece armazenado.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE(`/${rota}/{id}` as "/produtos/{id}", { params: { path: { id } } }));
      qc.invalidateQueries({ queryKey: [rota] });
      qc.invalidateQueries({ queryKey: ["total"] });
      toast(`${cfg.titulo.slice(0, -1)} excluído`);
      nav({ to: `/itens/${rota}` });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };

  const padrao = d.precos.find((p) => p.padrao) ?? d.precos[0];
  const minTotal = d.lojas.reduce((s, l) => s + (parseNum(l.minimo ?? "0") || 0), 0);
  const maxTotal = d.lojas.reduce((s, l) => s + (parseNum(l.maximo ?? "0") || 0), 0);
  const abas: { value: Aba; label: string; count?: number }[] = produto
    ? [
        { value: "valores", label: "Valores" },
        { value: "estoque", label: "Estoque" },
        ...(d.possui_variacoes ? [{ value: "variacoes" as Aba, label: "Variações", count: d.variacoes.length }] : []),
        ...(d.possui_composicao ? [{ value: "kit" as Aba, label: "Composição", count: d.componentes.length }] : []),
        { value: "movimentacoes", label: "Movimentações" },
        ...(!d.possui_variacoes && can("relatorios.custos.ver") ? [{ value: "custo" as Aba, label: "Custo por loja" }] : []),
        { value: "fiscal", label: "Fiscal" },
        { value: "fornecedores", label: "Fornecedores", count: d.fornecedores.length },
        { value: "detalhes", label: "Detalhes" },
        { value: "historico", label: "Histórico" },
      ]
    : [
        { value: "detalhes", label: "Detalhes" },
        { value: "fiscal", label: "Fiscal (NFS-e)" },
        { value: "fornecedores", label: "Fornecedores", count: d.fornecedores.length },
        { value: "historico", label: "Histórico" },
      ];

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={`/itens/${rota}`} className="back">
              <ArrowLeft className="ic sm" /> {cfg.titulo}
            </Link>
          </div>
          <h1 style={{ display: "flex", gap: 10, alignItems: "center" }}>
            {d.nome} {d.ativo ? <span className="status s-ok">Ativo</span> : <span className="status s-draft">Inativo</span>}
          </h1>
          <div className="sub">
            {cfg.titulo.slice(0, -1)} {d.codigo} · criado em {dataBR(d.criado_em)}
            {d.criado_por ? ` por ${d.criado_por}` : ""} · atualizado em {dataBR(d.atualizado_em)}
          </div>
        </div>
        <div className="actions">
          {can(`${cfg.perm}.excluir`) && (
            <button className="btn ghost" onClick={excluir}>
              <Trash className="ic" />
              Excluir
            </button>
          )}
          {produto && !d.possui_variacoes && d.ativo && can("canais.anuncios.publicar") && (
            <Link to="/canais/anuncios" search={{ publicar: d.id } as never} className="btn ghost" data-testid="ficha-publicar-canal">
              <Storefront className="ic" />
              Publicar no canal
            </Link>
          )}
          {produto && !d.possui_variacoes && d.ativo && can("vendas.orcamentos.criar|vendas.vendas.criar|estoque.ajustes.criar") && (
            <button type="button" className="btn ghost" onClick={() => setEspera(true)} data-testid="ficha-espera">
              <BellRinging className="ic" />
              Avisar na chegada do produto
            </button>
          )}
          <AgendarRetorno tipo="tarefa" origemTipo="item" origemId={d.id} className="btn ghost" titulo={`Tarefa sobre ${d.nome}`} />
          {produto && (
            <Link to="/itens/etiquetas" search={{ ids: d.id } as never} className="btn ghost">
              <Printer className="ic" />
              Etiqueta
            </Link>
          )}
          {can(`${cfg.perm}.editar`) && (
            <Link to={`/itens/${rota}/${id}/editar`} className="btn primary">
              <PencilSimple className="ic" />
              Editar
            </Link>
          )}
        </div>
      </div>

      {espera && <EsperaModal open onClose={() => setEspera(false)} item={{ id: d.id, nome: d.nome }} />}
      <TarefasDaConta origemTipo="item" origemId={d.id} />
      <div className="ficha">
        <aside className="ficha-card reveal">
          <div className="foto-prod">{foto ? <img src={foto} alt="" /> : <Package className="ic" />}</div>
          <dl className="kv">
            <dt>Código</dt>
            <dd className="mono">{d.codigo}</dd>
            {produto && (
              <>
                <dt>Cód. barras</dt>
                <dd className="mono">{d.codigo_barras || "SEM GTIN"}</dd>
                <dt>Grupo</dt>
                <dd>{d.grupo_nome || "Sem grupo"}</dd>
                <dt>Unidade</dt>
                <dd>{d.unidade_compra_sigla && d.unidade_compra_sigla !== d.unidade_sigla ? `${d.unidade_compra_sigla} (compra), com ${virgula(d.fator_compra)} ${d.unidade_sigla}` : d.unidade_sigla || "—"}</dd>
                {gerais.data?.localizacao_estoque && (
                  <>
                    <dt>Localização</dt>
                    <dd data-testid="ficha-localizacao">{d.localizacao || "—"}</dd>
                  </>
                )}
              </>
            )}
            <dt>Comissão</dt>
            <dd>{d.comissao_pct ? `${n2(d.comissao_pct)}%` : "—"}</dd>
          </dl>
          <div className="selos">
            {produto && d.movimenta_estoque && <span>Movimenta estoque</span>}
            {d.emite_nota && <span>Emite nota</span>}
            {produto && d.vendido_separado && <span>Vendido separado</span>}
            {d.possui_variacoes && <span>Com variações</span>}
            {d.possui_composicao && <span>Kit</span>}
          </div>
        </aside>

        <div className="ficha-main reveal">
          <Tabs items={abas} value={aba} onChange={setAba} />

          {aba === "valores" && (
            <>
              <div className="stats" style={{ gridTemplateColumns: `repeat(${Math.min(4, 2 + d.precos.length)}, minmax(0,1fr))`, marginTop: 16 }}>
                {d.custo_final != null && (
                  <div className="stat">
                    <div className="l">Custo final</div>
                    <div className="v num"><Brl v={d.custo_final} /></div>
                    <div className="d">
                      {brl(d.custo)} + {brl(parseNum(d.despesas_acessorias) + parseNum(d.outras_despesas))} de despesas
                    </div>
                  </div>
                )}
                {d.precos.slice(0, 2).map((p) => (
                  <div className="stat" key={p.tabela_id}>
                    <div className="l">{p.tabela_nome}</div>
                    <div className="v num"><Brl v={p.valor} /></div>
                    {d.custo_final != null && <div className="d">margem {n2(p.lucro_pct)}%</div>}
                  </div>
                ))}
                {d.custo_final != null && (
                  <div className="stat">
                    <div className="l">Custo médio</div>
                    <div className="v num">{d.custo_medio ? <Brl v={d.custo_medio} /> : "—"}</div>
                    <div className="d">calculado nas entradas de compra</div>
                  </div>
                )}
              </div>
              <div className="table-wrap">
                <table aria-label="Valores" className="cartoes-cel">
                  <thead>
                    <tr>
                      <th>Tabela de preço</th>
                      {d.custo_final != null && <th className="r">Margem sugerida</th>}
                      {d.custo_final != null && <th className="r">Valor sugerido</th>}
                      {d.custo_final != null && <th className="r">Margem usada</th>}
                      <th className="r">Valor de venda</th>
                    </tr>
                  </thead>
                  <tbody>
                    {d.precos.map((p) => (
                      <tr key={p.tabela_id}>
                        <td>
                          {p.tabela_nome} {p.padrao && <span className="status s-ok">Padrão</span>}
                        </td>
                        {d.custo_final != null && <td className="r num muted">{n2(p.lucro_sugerido)}%</td>}
                        {d.custo_final != null && <td className="r num muted">{brl(p.valor_sugerido)}</td>}
                        {d.custo_final != null && <td className="r num">{n2(p.lucro_pct)}%</td>}
                        <td className="r num">
                          <b>{brl(p.valor)}</b>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          )}

          {aba === "estoque" && (
            <>
              <div className="stats" style={{ gridTemplateColumns: "repeat(3, minmax(0,1fr))", marginTop: 16 }}>
                <div className="stat">
                  <div className="l">Estoque total</div>
                  <div className="v num">
                    {qtd(d.estoque_total)} {d.unidade_sigla}
                  </div>
                  <div className="d">{d.possui_variacoes ? "somando as variações" : contagem(d.lojas.length, "loja", "lojas")}</div>
                </div>
                <div className="stat">
                  <div className="l">Mínimo · Máximo</div>
                  <div className="v num">
                    {qtd(minTotal)} · {qtd(maxTotal)}
                  </div>
                  <div className="d">limites para alerta de reposição</div>
                </div>
                {d.custo_final != null && (
                  <div className="stat">
                    <div className="l">Valor em estoque</div>
                    <div className="v num"><Brl v={parseNum(d.estoque_total) * parseNum(d.custo_final)} /></div>
                    <div className="d">pelo custo final</div>
                  </div>
                )}
              </div>
              <ErroOpcoes q={aCaminho} oque="o estoque a caminho" />
              <div className="table-wrap">
                <table aria-label="Estoque" className="cartoes-cel">
                  <thead>
                    <tr>
                      <th>Loja</th>
                      <th className="r">Mínimo</th>
                      <th className="r">Máximo</th>
                      <th className="r">Atual</th>
                      {temCaminho && <th className="r" data-testid="col-a-caminho">A receber</th>}
                      <th>Situação</th>
                    </tr>
                  </thead>
                  <tbody>
                    {d.lojas.map((l) => {
                      const atual = d.possui_variacoes ? d.variacoes.reduce((s, v) => s + parseNum(v.estoque?.find((e) => e.loja_id === l.loja_id)?.atual ?? "0"), 0) : parseNum(l.atual ?? "0");
                      const min = parseNum(l.minimo ?? "0");
                      const max = parseNum(l.maximo ?? "0");
                      const sit = atual <= 0 ? ["s-atraso", "Sem estoque"] : min > 0 && atual < min ? ["s-vencer", "Abaixo do mínimo"] : max > 0 && atual > max ? ["s-novo", "Acima do máximo"] : ["s-ok", "Normal"];
                      return (
                        <tr key={l.loja_id}>
                          <td>{l.loja_nome}</td>
                          <td className="r num">{qtd(min)}</td>
                          <td className="r num">{qtd(max)}</td>
                          <td className="r num">
                            <b>{qtd(atual)}</b>
                            {!d.possui_variacoes && l.disponivel != null && parseNum(l.disponivel) !== atual && <small className={parseNum(l.disponivel) < 0 ? "estq neg" : "muted"} data-testid="disponivel-ficha"> · disponível {qtd(l.disponivel)}</small>}
                          </td>
                          {temCaminho && (
                            <td className="r num" data-label="A receber">
                              {(() => {
                                const c = caminhoDaLoja(l.loja_id);
                                return c ? (
                                  <span title={`Em trânsito, enviada desta loja e ainda não recebida: transferência${c.numeros.length > 1 ? "s" : ""} nº ${c.numeros.join(", ")}`} data-testid="a-caminho-valor">
                                    {qtd(c.quantidade)} <small className="muted">nº {c.numeros.join(", ")}</small>
                                  </span>
                                ) : (
                                  <span className="muted">—</span>
                                );
                              })()}
                            </td>
                          )}
                          <td>{d.movimenta_estoque ? <span className={`status ${sit[0]}`}>{sit[1]}</span> : <span className="muted">Não controla</span>}</td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
              {d.unidade_compra_sigla && d.unidade_compra_sigla !== d.unidade_sigla && (
                <p className="muted" style={{ marginTop: 12 }}>
                  Conversão de unidade: 1 {d.unidade_compra_sigla} na compra = {virgula(d.fator_compra)} {d.unidade_sigla} no estoque.
                </p>
              )}
              {rota === "produtos" && !d.possui_variacoes && <EmbalagensDaFicha id={id} base={d.unidade_sigla} />}
            </>
          )}

          {aba === "variacoes" && (
            <div className="table-wrap" style={{ marginTop: 16 }}>
              <table aria-label="Variações" className="cartoes-cel">
                <thead>
                  <tr>
                    <th>Variação</th>
                    <th>Código</th>
                    <th>Código de barras</th>
                    <th className="r">Preço</th>
                    <th className="r">Estoque</th>
                  </tr>
                </thead>
                <tbody>
                  {d.variacoes.map((v) => (
                    <tr key={v.id}>
                      <td>{v.variacao}</td>
                      <td className="mono muted">{v.codigo}</td>
                      <td className="mono muted">{v.codigo_barras || "SEM GTIN"}</td>
                      <td className="r num">{brl(v.valor ?? padrao?.valor)}</td>
                      <td className="r num">{qtd((v.estoque ?? []).reduce((s, e) => s + parseNum(e.atual ?? "0"), 0))}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          {aba === "kit" && (
            <div className="table-wrap" style={{ marginTop: 16 }}>
              <table aria-label="Composição" className="cartoes-cel">
                <thead>
                  <tr>
                    <th>Componente</th>
                    <th className="r">Quantidade</th>
                  </tr>
                </thead>
                <tbody>
                  {d.componentes.map((c) => (
                    <tr key={c.item_id}>
                      <td>
                        <Link to={`/itens/produtos/${c.item_id}`}>{c.nome}</Link>
                      </td>
                      <td className="r num">{qtd(c.quantidade)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          {aba === "movimentacoes" && <MovimentacoesPainel itemId={id} />}

          {aba === "custo" && <CustoProdutoPainel itemId={id} />}

          {aba === "fiscal" &&
            (produto ? (
              <div className="fsec" style={{ marginTop: 16 }}>
                <dl className="kv">
                  <dt>NCM</dt>
                  <dd className="mono">{d.ncm ? formatarNCM(d.ncm) : "—"}</dd>
                  <dt>CEST</dt>
                  <dd className="mono">{d.cest || "—"}</dd>
                  <dt>Origem</dt>
                  <dd>{d.origem !== null && d.origem !== undefined ? ORIGENS[d.origem] : "—"}</dd>
                  <dt>Benefício fiscal</dt>
                  <dd>{d.cod_beneficio || "—"}</dd>
                  <dt>FCI</dt>
                  <dd>{d.fci || "—"}</dd>
                  <dt>Produto específico</dt>
                  <dd>{d.produto_especifico === "nao" ? "Não" : d.produto_especifico}</dd>
                </dl>
                <h3 style={{ margin: "18px 0 8px", fontSize: 13.5 }}>Regras fiscais</h3>
                {d.regras_fiscais.length ? (
                  <table aria-label="Regras fiscais" className="cartoes-cel">
                    <thead>
                      <tr>
                        <th>Grupo de tributação</th>
                        {d.regras_fiscais.some((r) => r.natureza) && <th>Natureza de operação</th>}
                        <th>CFOP interno</th>
                        <th>CFOP interestadual</th>
                      </tr>
                    </thead>
                    <tbody>
                      {d.regras_fiscais.map((r, i) => (
                        <tr key={i}>
                          <td>{r.grupo_tributacao}</td>
                          {d.regras_fiscais.some((x) => x.natureza) && <td>{r.natureza || "Todas"}</td>}
                          <td className="mono">{r.cfop_interno || "—"}</td>
                          <td className="mono">{r.cfop_interestadual || "—"}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                ) : (
                  <p className="muted">Este produto não tem regra própria: aplica-se a tributação do grupo ou do NCM.</p>
                )}
              </div>
            ) : (
              <div className="fsec" style={{ marginTop: 16 }}>
                <dl className="kv">
                  <dt>Atividade</dt>
                  <dd>{d.fiscal_servico.atividade || "—"}</dd>
                  <dt>Código do serviço</dt>
                  <dd>{d.fiscal_servico.codigo_servico || "—"}</dd>
                  <dt>Cód. tributação</dt>
                  <dd>{d.fiscal_servico.codigo_tributacao || "—"}</dd>
                  <dt>NBS · CNAE</dt>
                  <dd>
                    {d.fiscal_servico.nbs || "—"} · {d.fiscal_servico.cnae || "—"}
                  </dd>
                  <dt>Alíquotas</dt>
                  <dd>
                    {(["iss", "cofins", "pis", "csll", "ir", "inss"] as const)
                      .filter((k) => d.fiscal_servico[k])
                      .map((k) => `${k.toUpperCase()} ${d.fiscal_servico[k]}%`)
                      .join(" · ") || "—"}
                  </dd>
                </dl>
              </div>
            ))}

          {aba === "fornecedores" &&
            (d.fornecedores.length ? (
              <>
                <ul className="mini-list" style={{ marginTop: 16 }}>
                  {d.fornecedores.map((x) => (
                    <li key={x.fornecedor_id} style={{ gridTemplateColumns: "1fr auto auto", gap: 12 }}>
                      <span>{x.nome}</span>
                      <span className="muted">{x.codigo_no_fornecedor ? `cód. ${x.codigo_no_fornecedor}` : x.telefone}</span>
                      <Link to={`/cadastros/fornecedores/${x.fornecedor_id}`}>Visualizar</Link>
                    </li>
                  ))}
                </ul>
                {produto && <PrecosFornecedor itemId={d.id} podeEditar={can(`${cfg.perm}.editar`)} />}
              </>
            ) : (
              <Empty title="Nenhum fornecedor vinculado" text="Vincule fornecedores para agilizar as compras." />
            ))}

          {aba === "detalhes" && (
            <div className="fsec" style={{ marginTop: 16 }}>
              <dl className="kv">
                {!produto && (
                  <>
                    {d.custo != null && <><dt>Valor de custo</dt><dd className="num">{brl(d.custo)}</dd></>}
                    <dt>Valor de venda</dt>
                    <dd className="num">{brl(d.valor_venda)}</dd>
                  </>
                )}
                {produto && (
                  <>
                    <dt>Peso bruto · líquido</dt>
                    <dd>
                      {d.peso_bruto ? `${qtd(d.peso_bruto)} kg` : "---"} · {d.peso_liquido ? `${qtd(d.peso_liquido)} kg` : "---"}
                    </dd>
                    <dt>Dimensões (L×A×C)</dt>
                    <dd>{d.largura || d.altura || d.comprimento ? `${qtd(d.largura)} × ${qtd(d.altura)} × ${qtd(d.comprimento)} cm` : "---"}</dd>
                  </>
                )}
                {(extras.data ?? []).map((c) => (
                  <div key={c.id} style={{ display: "contents" }}>
                    <dt>{c.nome}</dt>
                    <dd>{textoExtra(d.campos_extras[c.id])}</dd>
                  </div>
                ))}
                <dt>Lojas</dt>
                <dd>{d.lojas.map((l) => l.loja_nome || lojas.data?.find((x) => x.id === l.loja_id)?.nome).join(", ")}</dd>
                <dt>Descrição</dt>
                <dd style={{ whiteSpace: "pre-wrap" }}>{d.descricao || "—"}</dd>
              </dl>
              <ErroApoio consultas={[[lojas, OQUE.lojas], [extras, OQUE.extras]]} />
            </div>
          )}

          {aba === "historico" && (
            <Suspense fallback={<Spinner />}>
              <HistoricoValores rota={rota} id={id} />
            </Suspense>
          )}

          {aba === "historico" &&
            (
              <CorpoDaLista
                q={eventos}
                oque="o histórico"
              >
                <ul className="timeline big" style={{ marginTop: 16 }}>
                {(eventos.data ?? []).map((e) => (
                  <li key={e.id} className="done">
                    <span />
                    <div>
                      {acoes[e.acao] ?? e.acao}
                      {e.acao === "atualizado" && !!e.dados && <small className="mudancas">{((e.dados as { campos?: string[] }).campos ?? []).join(", ") || "sem alterações"}</small>}
                      {e.acao === "atualizado" && !!e.dados && <Mudancas dados={e.dados} />}
                      <small>
                        <ClockCounterClockwise className="ic sm" /> {dataHoraBR(e.criado_em)} · {e.ator_nome || "Sistema"}
                        {e.canal === "mcp" ? " · via agente de IA (MCP)" : ""}
                      </small>
                    </div>
                  </li>
                ))}
              </ul>
              </CorpoDaLista>
            )}
        </div>
      </div>
      {node}
    </>
  );
}
