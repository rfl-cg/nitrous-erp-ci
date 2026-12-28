import { CelulaProduto } from "../../ui/LinhaProduto";
import { msgErroSimples } from "../../lib/erro";
import { RodapePaginacao } from "../../ui/Paginacao";
import { type Schemas } from "@nitrous/api-client";
import { ClockCounterClockwise, MagnifyingGlass, Scales } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, useState } from "react";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { brl, dataHoraBR } from "../../lib/format";
import { brlCusto, numeroCasas, parseNum, qtd } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { useEstadoDaTela, useReiniciarNaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Field, Input, Modal, Spinner, useToast, ThAcoes, Textarea } from "../../ui/ui";
import { ChipFiltro } from "../../ui/ChipFiltro";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { nomeGrupo, useGrupos } from "../itens/comum";
import { OQUE } from "../../lib/nomes-apoio";
import { EstoqueTabs } from "./comum";
import "./custo-loja.css";
import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { ComMicrofone } from "../../ui/Microfone";

type Lista = Schemas["CustosLista"];
type Ficha = Schemas["CustoFicha"];

/** Custo com 2 a 4 casas: o médio por loja raramente fecha em centavos (R$ 3,325). */

/** Origem de uma mudança de valor (custo por loja e histórico de valores do item, IT-01). */
export const ORIGENS: Record<string, string> = {
  inicial: "Custo inicial",
  compra: "Compra",
  estorno_compra: "Estorno de compra",
  devolucao_compra: "Devolução ao fornecedor",
  transferencia: "Transferência",
  devolucao: "Devolução de venda",
  estorno_venda: "Estorno de venda",
  reavaliacao: "Reavaliação manual",
  tabela: "Tabela de preço",
  ficha: "Edição do cadastro",
  ajuste_em_massa: "Ajuste em massa",
  importacao: "Importação de planilha",
};

export function pctTxt(p: string): { txt: string; cls: string } {
  if (p === "") return { txt: "—", cls: "" };
  const n = Number(p);
  const txt = `${n > 0 ? "+" : n < 0 ? "−" : ""}${numeroCasas(Math.abs(n), 1)} %`;
  return { txt, cls: n > 0 ? "up" : n < 0 ? "dn" : "" };
}

const CustoLojaCelular = lazy(() => import("./celular/CustoLojaCelular"));

/** Estoque › Custo por loja: o custo médio de cada produto em cada loja, lado a lado (OE-21). */
export function CustosPorLoja() {
  return <VistaPorModo celular={<CustoLojaCelular />} mesa={<CustosPorLojaDeMesa />} />;
}

/** Os filtros da tela, os mesmos no computador e no celular: continuam quando a vista troca (aparelho girado). */
export function useFiltrosDeCusto() {
  const [busca, setBusca] = useEstadoDaTela("custos:busca", "");
  const q = useDebouncedValor(busca.trim(), 250);
  const [soDif, setSoDif] = useEstadoDaTela("custos:so-divergencia", false);
  const [grupoId, setGrupoId] = useEstadoDaTela("custos:grupo", "");
  return { busca, setBusca, q, soDif, setSoDif, grupoId, setGrupoId, consulta: { q: q || undefined, so_diferenca: soDif || undefined, grupo_id: grupoId || undefined } };
}

function CustosPorLojaDeMesa() {
  const can = useCan();
  const registrosPorPagina = useRegistrosPorPagina();
  const grupos = useGrupos();
  const { busca, setBusca, q, soDif, setSoDif, grupoId, setGrupoId, consulta } = useFiltrosDeCusto();
  const [page, setPage] = usePaginaQueReinicia(q); // volta à 1 junto com a busca atrasada, sem consulta com a página velha
  const lista = useQuery({
    queryKey: ["custos-estoque", q, soDif, grupoId, page, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/custos-estoque", { params: { query: { ...consulta, page, per_page: registrosPorPagina } } })),
    placeholderData: keepPreviousData,
    enabled: can("relatorios.custos.ver"),
  });
  if (!can("relatorios.custos.ver")) {
    return (
      <>
        <div className="page-head reveal">
          <div>
            <div className="eyebrow">Estoque › Custo médio</div>
            <h1>Custo por loja</h1>
          </div>
        </div>
        <Empty title="Sem permissão para ver custos" text="Solicite ao administrador a permissão «Ver custo, lucro e margem nos relatórios»." />
      </>
    );
  }
  const d = lista.data as Lista | undefined;
  const lojas = d?.lojas ?? [];
  const ativa = lojas[0];
  const filtrando = !!(q || soDif || grupoId);
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Estoque › Custo médio</div>
          <h1>Custo por loja</h1>
          <div className="sub">O custo médio de cada produto em cada loja, calculado com as compras e as transferências da própria loja.</div>
        </div>
        <div className="actions">
          {can("relatorios.estoque.ver") && (
            <Link to="/relatorios/estoque" className="btn">
              Valor do estoque
            </Link>
          )}
        </div>
      </div>
      <EstoqueTabs />
      <ErroApoio consultas={[[grupos, OQUE.grupos]]} />
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="os custos por loja"
        vazio={!d || (d.resumo.conferidos === 0 && !filtrando) ? <Empty icon={<Scales className="ic" />} title="Ainda sem custos por loja" text="O custo médio por loja começa na primeira compra depois da ativação. Nada do passado é recalculado." /> : null}
      >
        {() => d && (
          <>
          <div className="custo-resumo reveal" data-testid="resumo-custos">
            {d.resumo.valor_por_loja.map((v) => (
              <div key={v.loja_id}>
                <span>Valor do estoque ({v.nome})</span>
                <b className="num">{brl(v.valor)}</b>
              </div>
            ))}
            <div>
              <span>Produtos com custo diferente</span>
              <b className="num">{d.resumo.com_diferenca}</b>
              <small>de {d.resumo.conferidos} conferidos</small>
            </div>
            <div>
              <span>Reavaliações (30 dias)</span>
              <b className="num">{d.resumo.reavaliacoes_30_dias}</b>
            </div>
          </div>
          <div className="toolbar reveal">
            <ComMicrofone linha aoTexto={setBusca}>
              <input className="mini" value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Buscar produto" aria-label="Buscar produto" style={{ minWidth: 180 }} />
            </ComMicrofone>
            <button className={`chip ${soDif ? "on" : ""}`} aria-pressed={soDif} onClick={() => (setSoDif(!soDif), setPage(1))} data-testid="so-diferenca">
              Apenas com divergência
            </button>
            <ChipFiltro rotulo="Categoria" valor={grupoId} opcoes={(grupos.data ?? []).map((g) => ({ value: g.id, label: nomeGrupo(g) }))} aoEscolher={(v) => (setGrupoId(v), setPage(1))} alturaMax={320} comTitulo ausente="…" />
          </div>
          {d.items.length === 0 ? (
            <Empty icon={<MagnifyingGlass className="ic" />} title="Nenhum produto nesse recorte" text="Limpe os filtros para ver todos os produtos." />
          ) : (
            <TabelaResponsiva rotulo="Custo por loja"
              className="table-wrap reveal"
              colunas={[
                { id: "produto", label: "Produto", prioridade: 1 },
                ...lojas.map((l) => ({ id: l.id, label: l.nome, prioridade: 1 as const })),
                { id: "dif", label: "Diferença", prioridade: 1 },
                { id: "saldo", label: `Saldo ${ativa?.nome ?? ""}`, prioridade: 2 },
                { id: "valor", label: `Valor em estoque (${ativa?.nome ?? ""})`, prioridade: 2 },
                { id: "acoes", label: "", prioridade: 1, papel: "acoes" },
              ]}
            >
              <table className="custo-tabela" data-testid="tabela-custos">
                <thead>
                  <tr>
                    <th>Produto</th>
                    {lojas.map((l) => (
                      <th key={l.id} className="r">
                        {l.nome}
                      </th>
                    ))}
                    <th className="r">Diferença</th>
                    <th className="r">Saldo {ativa?.nome}</th>
                    <th className="r">Valor em estoque ({ativa?.nome})</th>
                    <ThAcoes />
                  </tr>
                </thead>
                <tbody>
                  {d.items.map((p, k) => {
                    const pc = pctTxt(p.diferenca_pct);
                    const a = p.lojas[0];
                    return (
                      <tr key={p.item_id} style={{ ["--i" as string]: k }} data-testid="custo-produto">
                        <td>
                          <CelulaProduto foto={p.foto_id}><b>{p.nome}</b> <span className="tt">{p.codigo}</span></CelulaProduto>
                        </td>
                        {p.lojas.map((c) => (
                          <td key={c.loja_id} className="r">
                            <span className="num" data-testid={`custo-${c.loja_id}`}>
                              {brlCusto(c.custo)}
                            </span>
                          </td>
                        ))}
                        <td className="r">
                          <span className={`num ${pc.cls}`}>{pc.txt}</span>
                        </td>
                        <td className="r">
                          <span className="num">
                            {qtd(a?.saldo)} {p.unidade}
                          </span>
                        </td>
                        <td className="r">
                          <span className="num">{brl(a?.valor)}</span>
                        </td>
                        <td className="r">
                          <Link to="/itens/produtos/$id" params={{ id: p.item_id }} search={{ aba: "custo" } as never} className="btn sm" aria-label={`Histórico de custo de ${p.nome}`}>
                            Histórico
                          </Link>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </TabelaResponsiva>
          )}
          <RodapePaginacao pagina={page} total={d.total} tamanho={registrosPorPagina} paginar={setPage} nome="produtos" esconder="tudo" />
          </>
        )}
      </CorpoDaLista>
    </>
  );
}

/** Curva em degraus (SVG simples, sem biblioteca): o custo da loja nos últimos 90 dias e, na ficha do item (IT-01), o histórico de preços e custos. */
export function Curva({ pontos, titulo, formato = brlCusto, periodo = "90 dias atrás → hoje" }: { pontos: { em: string; valor: string }[]; titulo: string; formato?: (v: number) => string; periodo?: string }) {
  const W = 600;
  const H = 120;
  const PAD = 6;
  if (pontos.length < 2) return null;
  const ts = pontos.map((p) => new Date(p.em).getTime());
  const vs = pontos.map((p) => Number(p.valor));
  const t0 = Math.min(...ts);
  const t1 = Math.max(...ts);
  const lo = Math.min(...vs);
  const hi = Math.max(...vs);
  const x = (t: number) => PAD + ((t - t0) / Math.max(t1 - t0, 1)) * (W - 2 * PAD);
  const y = (v: number) => (hi === lo ? H / 2 : H - PAD - ((v - lo) / (hi - lo)) * (H - 2 * PAD));
  let dpath = `M ${x(ts[0])} ${y(vs[0])}`;
  for (let i = 1; i < pontos.length; i++) dpath += ` H ${x(ts[i])} V ${y(vs[i])}`;
  return (
    <div className="custo-curva">
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={titulo} preserveAspectRatio="none">
        <path d={dpath} fill="none" stroke="var(--accent)" strokeWidth="2" vectorEffect="non-scaling-stroke" />
        {pontos.map((_, i) => (
          <circle key={i} cx={x(ts[i])} cy={y(vs[i])} r="3" fill="var(--accent)" vectorEffect="non-scaling-stroke" />
        ))}
      </svg>
      <div className="eixo">
        <span className="num">{formato(lo)}</span>
        <span>{periodo}</span>
        <span className="num">{formato(hi)}</span>
      </div>
    </div>
  );
}

/** Aba «Custo por loja» da ficha do produto: custo atual de cada loja, curva de 90 dias e histórico. */
export function CustoProdutoPainel({ itemId }: { itemId: string }) {
  const can = useCan();
  const qc = useQueryClient();
  const [lojaId, setLojaId] = useEstadoDaTela(`custo:${itemId}:loja`, "");
  const [page, setPage] = useEstadoDaTela(`custo:${itemId}:pagina`, 1);
  const [reav, setReav] = useEstadoDaTela(`custo:${itemId}:reavaliar`, false);
  const f = useQuery({
    queryKey: ["custo-produto", itemId, lojaId, page],
    queryFn: () => api.call(api.client.GET("/custos-estoque/{id}", { params: { path: { id: itemId }, query: { loja_id: lojaId || undefined, page, per_page: 20 } } })),
    placeholderData: keepPreviousData,
    enabled: can("relatorios.custos.ver"),
  });
  if (!can("relatorios.custos.ver")) return <Empty title="Sem permissão para ver custos" text="Solicite ao administrador a permissão «Ver custo, lucro e margem nos relatórios»." />;
  if (f.isLoading) return <Spinner />;
  if (erroDoDetalhe(f)) return <ErroCarregar q={f} oque="o custo do produto" />;
  const d = f.data as Ficha | undefined;
  if (!d || d.lojas.length === 0) return <Empty title="Sem custo por loja" text="Serviços e produtos sem lojas não têm custo de estoque." />;
  const loja = d.lojas.find((l) => l.loja_id === d.loja_id) ?? d.lojas[0];
  return (
    <div className="custo-painel" data-testid="custo-painel">
      <div className="custo-cabeca">
        <div className="custo-lojas">
          {d.lojas.map((l) => (
            <button key={l.loja_id} type="button" className={`custo-loja ${l.loja_id === d.loja_id ? "on" : ""}`} onClick={() => (setLojaId(l.loja_id), setPage(1))} aria-pressed={l.loja_id === d.loja_id} data-testid={`custo-loja-${l.loja_id}`}>
              <span>
                {l.nome}
                {l.cnpj && <small> (CNPJ {l.cnpj})</small>}
              </span>
              <b className="num">{brlCusto(l.custo)}</b>
              <small>
                custo médio · {qtd(l.saldo)} un. · {brl(l.valor)}
                {!l.proprio && " · custo do cadastro"}
              </small>
            </button>
          ))}
        </div>
        {d.pode_reavaliar && (
          <button className="btn" onClick={() => setReav(true)} data-testid="reavaliar-custo">
            <Scales className="ic" />
            Reavaliar custo
          </button>
        )}
      </div>
      <h4 className="custo-tit">Custo médio da {loja.nome} · últimos 90 dias</h4>
      <Curva pontos={d.curva.map((p) => ({ em: p.em, valor: p.custo }))} titulo={`Custo médio da ${loja.nome} nos últimos 90 dias`} />
      <h4 className="custo-tit">Histórico de reavaliação</h4>
      {d.historico.length === 0 ? (
        <Empty icon={<ClockCounterClockwise className="ic" />} title="Ainda sem histórico" text="Cada compra, transferência, devolução ou reavaliação que altera o custo desta loja aparece aqui." />
      ) : (
        <>
          <TabelaResponsiva rotulo="Histórico de reavaliação"
            className="table-wrap"
            colunas={[
              { id: "q", label: "Data", prioridade: 1 },
              { id: "o", label: "Origem", prioridade: 1 },
              { id: "a", label: "Valor atual", prioridade: 1 },
              { id: "d", label: "Novo valor", prioridade: 1 },
              { id: "p", label: "Por", prioridade: 2 },
            ]}
          >
            <table data-testid="historico-custo">
              <thead>
                <tr>
                  <th>Data</th>
                  <th>Origem</th>
                  <th className="r">Valor atual</th>
                  <th className="r">Novo valor</th>
                  <th>Por</th>
                </tr>
              </thead>
              <tbody>
                {d.historico.map((m) => (
                  <tr key={m.id} data-testid="custo-mudanca">
                    <td>{dataHoraBR(m.quando)}</td>
                    <td>
                      <b>{ORIGENS[m.origem] ?? m.origem}</b>
                      {m.descricao && m.origem !== "reavaliacao" && <small className="muted"> · {m.descricao}</small>}
                      {m.motivo && <small className="muted"> · {m.motivo}</small>}
                    </td>
                    <td className="r num">{m.antes ? brlCusto(m.antes) : "—"}</td>
                    <td className="r num">{brlCusto(m.depois)}</td>
                    <td>{m.por}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          <RodapePaginacao pagina={page} total={d.historico_total} tamanho={d.per_page} paginar={setPage} nome="alterações" esconder="tudo" />
        </>
      )}
      <p className="muted custo-nota">O histórico apenas acrescenta registros: o passado não é alterado. A venda registra o custo da loja vendedora no momento.</p>
      <ReavaliarCusto
        aberto={reav}
        onClose={() => setReav(false)}
        ficha={d}
        onFeito={() => {
          setReav(false);
          qc.invalidateQueries({ queryKey: ["custo-produto", itemId] });
          qc.invalidateQueries({ queryKey: ["custos-estoque"] });
        }}
      />
    </div>
  );
}

/** «Reavaliar custo»: muda o custo médio de uma loja daqui para frente; o motivo é obrigatório e fica no histórico. */
function ReavaliarCusto({ aberto, onClose, ficha, onFeito }: { aberto: boolean; onClose: () => void; ficha: Ficha; onFeito: () => void }) {
  const toast = useToast();
  const chave = `reavaliar:${ficha.item_id}`;
  const [lojaId, setLojaId] = useEstadoDaTela(`${chave}:loja`, ficha.loja_id);
  const [custo, setCusto] = useEstadoDaTela(`${chave}:custo`, "");
  const [motivo, setMotivo] = useEstadoDaTela(`${chave}:motivo`, "");
  const [tentou, setTentou] = useEstadoDaTela(`${chave}:tentou`, false);
  const [salvando, setSalvando] = useState(false);
  // limpa ao abrir; girar o aparelho não apaga o que foi digitado
  useReiniciarNaTela(chave, `${aberto}:${ficha.loja_id}`, () => {
    if (aberto) (setLojaId(ficha.loja_id), setCusto(""), setMotivo(""), setTentou(false));
  });
  const loja = ficha.lojas.find((l) => l.loja_id === lojaId) ?? ficha.lojas[0];
  const novo = parseNum(custo);
  const atual = Number(loja?.custo ?? 0);
  const custoValido = novo >= 0; // zero vale (bonificação); vazio dá NaN e não vale
  const erroCusto = tentou && !custoValido ? "Informe o novo custo (zero ou mais)." : undefined;
  const erroMotivo = tentou && !motivo.trim() ? "Informe o motivo da reavaliação." : undefined;
  const efeito = custoValido ? parseNum(loja?.saldo ?? "0") * (novo - atual) : 0;
  const confirmar = async () => {
    setTentou(true);
    if (!custoValido || !motivo.trim()) return;
    setSalvando(true);
    try {
      await api.call(api.client.POST("/custos-estoque/reavaliacoes", { body: { item_id: ficha.item_id, loja_id: lojaId, custo: String(novo), motivo: motivo.trim() } }));
      toast("Custo reavaliado.");
      onFeito();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível reavaliar agora."), "erro");
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Modal
      open={aberto}
      onClose={onClose}
      title="Reavaliar custo"
      footer={
        <>
          <button className="btn" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={confirmar} disabled={salvando} data-testid="confirmar-reavaliacao">
            Reavaliar
          </button>
        </>
      }
    >
      <div className="custo-dialogo">
        <p className="custo-aviso">
          Altera o custo médio a partir de agora na <b>{loja?.nome}</b>. As vendas já feitas mantêm o custo que tinham.
          {custoValido && (
            <>
              {" "}
              O valor do estoque é alterado em <b className="num">{brl(efeito)}</b>.
            </>
          )}
        </p>
        <div className="fgrid">
          <Field label="Produto">
            <Input value={ficha.nome} readOnly aria-label="Produto" />
          </Field>
          <Field label="Loja">
            <select value={lojaId} onChange={(e) => setLojaId(e.target.value)} aria-label="Loja da reavaliação" disabled={ficha.lojas.length < 2}>
              {ficha.lojas.map((l) => (
                <option key={l.loja_id} value={l.loja_id}>
                  {l.nome}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Custo atual">
            <Input value={brlCusto(loja?.custo)} readOnly aria-label="Custo atual" />
          </Field>
          <Field label="Novo custo" req error={erroCusto}>
            <Input kind="moeda" value={custo} onChange={(e) => setCusto(e.target.value)} placeholder="0,00" aria-label="Novo custo" />
          </Field>
          <Field label="Motivo" req error={erroMotivo} span={2}>
            <Textarea value={motivo} onChange={(e) => setMotivo(e.target.value)} maxLength={300} rows={2} aria-label="Motivo da reavaliação" placeholder="Ex.: Correção da nota de compra 905 (frete rateado)" />
          </Field>
        </div>
      </div>
    </Modal>
  );
}
