import { CelulaProduto, comUnidade, LinhaProduto } from "../../ui/LinhaProduto";
import { useFormatosGerais } from "../../lib/gerais";
import { msgErro } from "../../lib/erro";
import { RodapePaginacao } from "../../ui/Paginacao";
import { useSaidaSegura } from "../../lib/saida-segura";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowsDownUp, ArrowUUpLeft, Check, Copy, MagnifyingGlass, Money, Plus, Ticket } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { brl, digits } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { Empty, Field, Modal, Select, Spinner, useToast, Input } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar } from "../../ui/ErroCarregar";
import { useCopiar } from "../../ui/useCopiar";
import { dataBRd, VendasTabs } from "./comum";
import { NotaDaDevolucao } from "../fiscal/NotaDaDevolucao";
import { BotoesComprovanteVale } from "./Vales";
import { fmtDataHora } from "../../lib/datas";
import { useDebouncedValor } from "../../lib/debounce";
import { apiNum, arred, decimalEditavel, parseNum } from "../../lib/numeros";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

type Venda = Schemas["VendaParaDevolucao"];
type Feita = Schemas["Devolucao"];

const dataHora = (iso: string) => fmtDataHora(iso);
const TIPO = { devolucao: "Devolução", troca: "Troca" } as const;

export function DevolucoesLista() {
  const fmt = useFormatosGerais();
  const [detalhe, setDetalhe] = useState<string | null>(() => new URLSearchParams(window.location.search).get("devolucao"));
  const dev = useQuery({
    queryKey: ["/devolucoes", detalhe],
    enabled: Boolean(detalhe),
    queryFn: () => api.call(api.client.GET("/devolucoes/{id}", { params: { path: { id: detalhe! } } })),
  });
  const can = useCan();
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [f, setF] = useState({ pedido_numero: "", de: "", ate: "", valor_de: "", valor_ate: "", tipo: "" });
  const lista = useQuery({
    queryKey: ["/devolucoes", busca, f],
    queryFn: () =>
      api.call(
        api.client.GET("/devolucoes", {
          params: { query: { q: busca || undefined, pedido_numero: Number(f.pedido_numero) || undefined, de: f.de || undefined, ate: f.ate || undefined, valor_de: f.valor_de || undefined, valor_ate: f.valor_ate || undefined, tipo: (f.tipo || undefined) as "troca" | undefined, per_page: 100 } },
        }),
      ),
    placeholderData: keepPreviousData,
  });
  const itens = lista.data?.items ?? [];
  const novo = can("vendas.devolucoes.criar") && (
    <Link to="/vendas/devolucoes/nova" className="btn primary" data-testid="nova-devolucao">
      <Plus className="ic" />
      Nova devolução
    </Link>
  );
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>Trocas e devoluções</h1>
        </div>
        <div className="actions">
          {can("vendas.vales.ver") && (
            <Link to="/vendas/vale-compras" className="btn ghost">
              <Ticket className="ic" />
              Vale-compras
            </Link>
          )}
          {novo}
        </div>
      </div>
      <VendasTabs />
      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar devolução" placeholder="Cliente, código ou nº da venda"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/devolucoes", { params: { query: { q: t, tipo: (f.tipo || undefined) as "troca" | undefined, de: f.de || undefined, ate: f.ate || undefined, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (d) => ({ titulo: `Devolução nº ${d.codigo} · ${d.cliente_nome || "Consumidor"}`, detalhe: [`Venda nº ${d.pedido_numero}`, d.loja_nome].filter(Boolean).join(" · "), colunas: [{ titulo: "Valor", valor: brl(d.valor) }] }),
            abrir: (d) => setDetalhe(d.id),
          }}
        />
        <input className="num" style={{ width: 110 }} value={f.pedido_numero} onChange={(e) => setF({ ...f, pedido_numero: digits(e.target.value) })} placeholder="Nº venda" aria-label="Número da venda" />
        <input type="date" value={f.de} onChange={(e) => setF({ ...f, de: e.target.value })} aria-label="Devolvido de" />
        <input type="date" value={f.ate} onChange={(e) => setF({ ...f, ate: e.target.value })} aria-label="Devolvido até" />
        <input className="num" style={{ width: 100 }} value={f.valor_de} onChange={(e) => setF({ ...f, valor_de: e.target.value })} placeholder="Valor de" aria-label="Valor de" />
        <input className="num" style={{ width: 100 }} value={f.valor_ate} onChange={(e) => setF({ ...f, valor_ate: e.target.value })} placeholder="Valor até" aria-label="Valor até" />
        <Select value={f.tipo} onChange={(e) => setF({ ...f, tipo: e.target.value })} placeholder="Troca e devolução" options={[{ value: "devolucao", label: "Só devoluções" }, { value: "troca", label: "Só trocas" }]} aria-label="Tipo" style={{ width: 170 }} />
      </div>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as devoluções"
        vazio={itens.length === 0 ? <Empty icon={<ArrowsDownUp className="ic" />} title="Nenhuma troca ou devolução" text="Selecione uma venda para devolver ou trocar itens. O estoque é devolvido e o valor é restituído em dinheiro ou em vale-compra." action={novo} /> : null}
      >
        <>
          <TabelaResponsiva rotulo="Trocas e devoluções" className="table-wrap reveal"><table>
              <thead>
                <tr>
                  <th>Código</th>
                  <th>Pedido</th>
                  <th>Cliente</th>
                  <th>Tipo</th>
                  <th>Situação</th>
                  <th>Devolvido em</th>
                  <th>Loja</th>
                  <th className="r">Valor</th>
                </tr>
              </thead>
              <tbody>
                {itens.map((d, k) => (
                  <tr key={d.id} style={{ ["--i" as string]: k }} data-testid="linha-devolucao">
                    <td className="mono"><button className="btn ghost" onClick={() => setDetalhe(d.id)} aria-label={`Ver devolução nº ${d.codigo}`}>{d.codigo}</button></td>
                    <td className="mono">
                      <Link to="/vendas/$id" params={{ id: d.pedido_id }}>
                        {d.pedido_numero}
                      </Link>
                    </td>
                    <td>{d.cliente_nome || <span className="muted">Consumidor</span>}</td>
                    <td>
                      {TIPO[d.tipo]}
                      <span className="pill-t">{d.destino === "vale" ? (d.vale_codigo ? `vale ${d.vale_codigo}` : "abatimento") : "dinheiro"}</span>
                    </td>
                    <td>Concluída</td>
                    <td>{dataHora(d.devolvido_em)}</td>
                    <td>{d.loja_nome}</td>
                    <td className="r num">{brl(d.valor)}</td>
                  </tr>
                ))}
              </tbody>
            </table></TabelaResponsiva>
          <RodapePaginacao total={lista.data?.total ?? 0} nome="devolução" plural="devoluções" extra={<b className="num">{brl(lista.data?.soma)}</b>} botoes={false} />
        </>
      </CorpoDaLista>
      <Modal open={Boolean(detalhe)} onClose={() => setDetalhe(null)} title={dev.data ? `${TIPO[dev.data.tipo]} nº ${dev.data.codigo}` : "Devolução"}>
        {dev.isError ? <p role="alert">Não foi possível consultar a devolução.</p> : dev.data ? (
          <>
            <p>Venda nº {dev.data.pedido_numero} · {brl(dev.data.valor)}</p>
            <ul className="lp-lista">
              {dev.data.itens.map((it) => (
                <LinhaProduto key={it.ordem} foto={it.foto_id} nome={it.nome} colunas={[{ titulo: "Quantidade", valor: comUnidade(fmt.qtd(it.quantidade), it.unidade) }, { titulo: "Preço", valor: fmt.valorUnit(it.valor_unit) }, { titulo: "Total", valor: brl(it.valor) }]} />
              ))}
            </ul>
            <NotaDaDevolucao key={dev.data.id} tipo="venda" id={dev.data.id} notaId={dev.data.nota_fiscal_id} />
          </>
        ) : <Spinner />}
      </Modal>
    </>
  );
}

export function DevolucaoNova() {
  const venda = new URLSearchParams(window.location.search).get("venda") ?? "";
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas · Trocas e devoluções</div>
          <h1>Nova troca ou devolução</h1>
        </div>
        <div className="actions">
          <Link to="/vendas/devolucoes" className="btn ghost">
            Voltar à lista
          </Link>
        </div>
      </div>
      <DevolucaoAssistente numeroInicial={venda} />
    </>
  );
}

/** Assistente em 2 passos: (1) achar a venda e o tipo; (2) itens, quantidades e destino do valor. */
export function DevolucaoAssistente({ numeroInicial = "" }: { numeroInicial?: string }) {
  const fmt = useFormatosGerais();
  const [copiarComAviso] = useCopiar();
  const can = useCan();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const [por, setPor] = useState("venda");
  const [tipo, setTipo] = useState<"devolucao" | "troca">("devolucao");
  const [numero, setNumero] = useState(numeroInicial);
  const [serie, setSerie] = useState("");
  const [pedeSerie, setPedeSerie] = useState(false);
  const [venda, setVenda] = useState<Venda | null>(null);
  const [erro, setErro] = useState("");
  const [qtds, setQtds] = useState<Record<number, string>>({});
  const [destino, setDestino] = useState<"estorno" | "vale">("estorno");
  const [obs, setObs] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [feita, setFeita] = useState<Feita | null>(null);
  const intencao = useIntencao();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const [abrindo, setAbrindo] = useState(false);
  // ROB-56: sujo = o que a pessoa digitou ou escolheu difere do começo (número, tipo de busca, quantidades, observação); registrada a devolução, sair não pergunta
  const saida = useSaidaSegura(!feita && (numero !== numeroInicial || por !== "venda" || obs !== "" || Object.values(qtds).some((v) => v !== "")));

  const buscar = async (n = numero, t = tipo) => {
    setErro("");
    try {
      const v = await api.call(api.client.GET("/devolucoes/venda", { params: { query: { por: por as "venda", numero: n.trim(), ...(por !== "venda" && pedeSerie && serie.trim() ? { serie: serie.trim() } : {}) } } }));
      setVenda(v);
      setQtds({});
      setTipo(t);
      setDestino(t === "troca" ? "vale" : "estorno");
    } catch (e) {
      setVenda(null);
      setPedeSerie(e instanceof ApiError && "serie" in e.fields);
      setErro(msgErro(e, "Não foi possível buscar a venda"));
    }
  };
  useEffect(() => {
    if (numeroInicial) buscar(numeroInicial);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- busca o número do link uma vez, na montagem
  }, []);

  const porNota = por !== "venda";
  const linhas = venda?.itens ?? [];
  const estimado = arred(linhas.reduce((s, l) => s + (parseNum(qtds[l.ordem] ?? "") || 0) * (parseNum(l.valor_unit) || 0), 0));
  const escolhidos = linhas.filter((l) => (parseNum(qtds[l.ordem] ?? "") || 0) > 0);
  const trocaTipo = (t: "devolucao" | "troca") => (setTipo(t), setDestino(t === "troca" ? "vale" : destino));

  const confirmar = async () => {
    if (!venda) return;
    if (escolhidos.length === 0) return setErro("Informe a quantidade de pelo menos um item.");
    setEnviando(true);
    setErro("");
    try {
      const body = { pedido_id: venda.pedido_id, tipo, destino: tipo === "troca" ? ("vale" as const) : destino, observacao: obs, itens: escolhidos.map((l) => ({ ordem: l.ordem, quantidade: apiNum(qtds[l.ordem]) })) };
      const d = await comGerente((codigo_gerente) =>
        intencao(body, (chave) => api.call(api.client.POST("/devolucoes", { params: { header: cabecalhoIdempotencia(chave) }, body: { ...body, codigo_gerente } }))),
      );
      if (!d) return;
      qc.invalidateQueries({ queryKey: ["/devolucoes"] });
      qc.invalidateQueries({ queryKey: ["/vales-compra"] });
      qc.invalidateQueries({ queryKey: ["/vendas"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
      setFeita(d);
    } catch (e) {
      const msg = msgErro(e, "Não foi possível registrar");
      setErro(msg);
      toast(msg, "erro");
    } finally {
      setEnviando(false);
    }
  };

  const abrirVendaNova = async () => {
    if (!feita) return;
    setAbrindo(true);
    try {
      const p = await api.call(api.client.POST("/devolucoes/{id}/venda-nova", { params: { path: { id: feita.id } } }));
      qc.invalidateQueries({ queryKey: ["/vendas"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
      nav({ to: "/vendas/$id/editar", params: { id: p.id } });
    } catch (e) {
      toast(msgErro(e, "Não foi possível abrir a venda nova"), "erro");
      setAbrindo(false);
    }
  };

  if (feita)
    return (
      <section className="fsec reveal" data-testid="devolucao-feita">
        <div className="dev-ok">
          <h2>
            <Check className="ic" /> {TIPO[feita.tipo]} nº {feita.codigo} registrada
          </h2>
          <p>
            Venda nº {feita.pedido_numero} · <b className="num">{brl(feita.valor)}</b> · {feita.estoque_devolvido ? "estoque devolvido" : "a venda não tinha baixado o estoque"}
          </p>
          {Number(feita.abatido) > 0 && <p>Abatido das contas a receber: {brl(feita.abatido)}.</p>}
          {Number(feita.a_devolver) === 0 ? <p>Não há valor a devolver ao cliente.</p> : feita.destino === "estorno" ? (
            <p className="muted">Devolva o valor em dinheiro ao cliente. A saída foi lançada no Financeiro como pagamento da devolução.</p>
          ) : (
            <>
              <p className="muted">Vale-compra gerado. O cliente usa este código como forma de pagamento (Vale-compra) na venda.</p>
              <div className="cod-vale" data-testid="codigo-vale">
                {feita.vale_codigo}
              </div>
              <small className="muted">Saldo: {brl(feita.vale_saldo)}</small>
              <button className="btn" onClick={() => copiarComAviso(feita.vale_codigo, { ok: "Código do vale copiado", falha: "Não foi possível copiar o código. Selecione o texto e copie com Ctrl+C." })}>
                <Copy className="ic" />
                Copiar código
              </button>
              {feita.vale_id && (
                <div style={{ display: "flex", gap: 8, flexWrap: "wrap", justifyContent: "center" }}>
                  <BotoesComprovanteVale id={feita.vale_id} />
                </div>
              )}
            </>
          )}
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            {(feita.lancou_financeiro ? can("financeiro.pagar.ver") : can("financeiro.receber.ver")) && (
              <Link className="btn" to={feita.lancou_financeiro ? "/financeiro/contas-a-pagar" : "/financeiro/contas-a-receber"} search={{ origem: feita.lancou_financeiro ? "devolucao" : "venda", origem_id: feita.lancou_financeiro ? feita.id : feita.pedido_id } as never}>Ver no financeiro</Link>
            )}
            {feita.tipo === "troca" && feita.vale_codigo && (
              <button className="btn primary" onClick={() => nav({ to: "/vendas/novo", search: { vale: feita.vale_codigo, cliente: feita.cliente_id ?? undefined, clienteNome: feita.cliente_nome || undefined } as never })} data-testid="vender-com-vale">
                Vender com este vale
              </button>
            )}
            {feita.tipo === "troca" && feita.vale_codigo && can("vendas.vendas.criar") && (
              <button className="btn primary" disabled={abrindo} onClick={abrirVendaNova} data-testid="abrir-venda-credito">
                Abrir nova venda com este crédito
              </button>
            )}
            <NotaDaDevolucao tipo="venda" id={feita.id} notaId={feita.nota_fiscal_id} />
            <Link to="/vendas/devolucoes" className="btn">
              Ver devoluções
            </Link>
          </div>
        </div>
      </section>
    );

  return (
    <section className="fsec reveal">
      {saida.node}
      {gerenteNode}
      <div className="dev-passos" aria-label="Passos">
        <span aria-current={!venda ? "step" : undefined}>1 · Selecione a venda</span>
        <span aria-current={venda ? "step" : undefined}>2 · Itens e destino do valor</span>
      </div>
      {!venda ? (
        <>
          <h2 style={{ marginTop: 0 }}>Selecione a venda devolvida à loja</h2>
          <div className="fgrid g4">
            <Field label="Buscar pedido por" req>
              <select
                value={por}
                onChange={(e) => (setPor(e.target.value), setNumero(""), setSerie(""), setPedeSerie(false), setErro(""))}
                aria-label="Buscar pedido por"
                data-testid="buscar-por"
              >
                <option value="venda">Número da venda</option>
                <option value="nfe">NF-e</option>
                <option value="nfce">NFC-e</option>
              </select>
            </Field>
            <Field label="Tipo de movimentação" req>
              <select value={tipo} onChange={(e) => trocaTipo(e.target.value as "troca")} aria-label="Tipo de movimentação">
                <option value="devolucao">Devolução</option>
                <option value="troca">Troca</option>
              </select>
            </Field>
            <Field como="div" label={porNota ? "Número ou chave de acesso" : "Número"} req error={erro}>
              <div className="inbtn">
                <Input
                  className="num"
                  inputMode={porNota ? "text" : "numeric"}
                  value={numero}
                  onChange={(e) => (setNumero(porNota ? e.target.value.toUpperCase().replace(/[^0-9A-Z/-]/g, "") : digits(e.target.value)), setSerie(""), setPedeSerie(false))}
                  onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), buscar())}
                  aria-label={porNota ? `Número ou chave de acesso da ${por === "nfe" ? "NF-e" : "NFC-e"}` : "Número da venda"}
                  autoFocus
                  data-testid="numero-venda"
                />
                <button className="btn" onClick={() => buscar()} aria-label="Buscar venda" data-testid="buscar-venda">
                  <MagnifyingGlass className="ic" />
                </button>
              </div>
            </Field>
            {porNota && pedeSerie && (
              <Field label="Série" req>
                <input className="num" inputMode="numeric" value={serie} onChange={(e) => setSerie(digits(e.target.value))} onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), buscar())} aria-label="Série da nota" data-testid="serie-nota" />
              </Field>
            )}
          </div>
          {porNota && <small className="muted" data-testid="msg-leitor">Use o leitor de código de barras na chave da nota (ou cole os 44 caracteres), ou digite o número. Apenas notas autorizadas são aceitas.</small>}
          <small className="muted">Na troca, o valor dos itens é convertido em vale-compra para pagar a nova venda. Na devolução, selecione entre dinheiro e vale.</small>
        </>
      ) : (
        <>
          <h2 style={{ marginTop: 0 }}>
            {TIPO[tipo]} da venda nº {venda.numero}
          </h2>
          <div className="dev-venda">
            <div>
              <small>Cliente</small>
              <b>{venda.cliente_nome || "Consumidor"}</b>
            </div>
            <div>
              <small>Data</small>
              <b>{dataBRd(venda.data)}</b>
            </div>
            <div>
              <small>Total da venda</small>
              <b className="num">{brl(venda.total)}</b>
            </div>
            <div>
              <small>Já devolvido</small>
              <b className="num">{brl(venda.ja_devolvido)}</b>
            </div>
            <div>
              <small>Situação</small>
              <b>{venda.situacao_nome}</b>
            </div>
          </div>
          {!venda.pode_devolver ? (
            <p className="erro-txt" role="alert">
              {venda.motivo}
            </p>
          ) : (
            <>
              {!venda.estoque_lancado && <p className="muted">Esta venda não baixou o estoque: apenas o valor é devolvido; o estoque não é alterado.</p>}
              <TabelaResponsiva rotulo={`${TIPO[tipo]} da venda nº ${venda.numero}`} className="table-wrap"><table>
                  <thead>
                    <tr>
                      <th>Item</th>
                      <th className="r">Vendido</th>
                      <th className="r">Devolvido</th>
                      <th className="r">Valor un.</th>
                      <th className="r">Devolver</th>
                    </tr>
                  </thead>
                  <tbody>
                    {linhas.map((l) => (
                      <tr key={l.ordem}>
                        <td>
                          <CelulaProduto foto={l.foto_id}>
                            <div className="cell-name">
                              <b>{l.nome}</b>
                              <small>{[l.codigo, l.variacao].filter(Boolean).join(" · ")}</small>
                            </div>
                          </CelulaProduto>
                        </td>
                        <td className="r num">
                          {fmt.qtd(l.vendido)} {l.unidade}
                        </td>
                        <td className="r num">{fmt.qtd(l.devolvido)}</td>
                        <td className="r num">{fmt.valorUnit(l.valor_unit)}</td>
                        <td className="r">
                          {parseNum(l.disponivel) > 0 ? (
                            <span style={{ display: "inline-flex", gap: 4 }}>
                              <input className="cell num dev-qtd" inputMode="decimal" value={qtds[l.ordem] ?? ""} placeholder="0" onChange={(e) => setQtds({ ...qtds, [l.ordem]: e.target.value })} aria-label={`Quantidade a devolver de ${l.nome}`} />
                              <button className="btn ghost" onClick={() => setQtds({ ...qtds, [l.ordem]: decimalEditavel(l.disponivel, 0) })} aria-label={`Devolver tudo de ${l.nome}`}>
                                Tudo
                              </button>
                            </span>
                          ) : (
                            <span className="muted">já devolvido</span>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table></TabelaResponsiva>
              <div className="dev-destino" role="radiogroup" aria-label="Destino do valor" {...radiosTeclado()}>
                <button type="button" role="radio" aria-checked={destino === "estorno"} disabled={tipo === "troca"} onClick={() => setDestino("estorno")} data-testid="destino-estorno">
                  <b>
                    <Money className="ic" /> Estorno em dinheiro
                  </b>
                  <small className="muted">Gera uma saída em dinheiro no Financeiro (contas a pagar), vinculada à devolução.</small>
                </button>
                <button type="button" role="radio" aria-checked={destino === "vale"} onClick={() => setDestino("vale")} data-testid="destino-vale">
                  <b>
                    <Ticket className="ic" /> Vale-compra
                  </b>
                  <small className="muted">{tipo === "troca" ? "Na troca, o valor é sempre convertido em vale para pagar a nova venda." : "Gera um vale com código e saldo para o cliente usar depois."}</small>
                </button>
              </div>
              <Field label="Observação">
                <input value={obs} onChange={(e) => setObs(e.target.value)} maxLength={300} aria-label="Observação da devolução" />
              </Field>
              {erro && (
                <p className="erro-txt" role="alert">
                  {erro}
                </p>
              )}
              <div style={{ display: "flex", gap: 8, alignItems: "center", marginTop: 12, flexWrap: "wrap" }}>
                <button className="btn" onClick={() => (setVenda(null), setErro(""))}>
                  <ArrowUUpLeft className="ic" />
                  Alterar a venda
                </button>
                <button className="btn primary" onClick={confirmar} disabled={enviando || escolhidos.length === 0} data-testid="confirmar-devolucao">
                  <Check className="ic" />
                  Confirmar {tipo === "troca" ? "troca" : "devolução"}
                </button>
                <span className="muted">
                  A devolver: <b className="num">{brl(estimado)}</b>
                </span>
              </div>
            </>
          )}
          {!venda.pode_devolver && (
            <div style={{ marginTop: 12 }}>
              <button className="btn" onClick={() => setVenda(null)}>
                Buscar outra venda
              </button>
            </div>
          )}
        </>
      )}
    </section>
  );
}
