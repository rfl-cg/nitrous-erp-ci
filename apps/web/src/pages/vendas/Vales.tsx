import { ehNaoEncontrado, msgErroSimples, temErrosDeCampo } from "../../lib/erro";
import { RodapePaginacao } from "../../ui/Paginacao";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { CalendarPlus, Check, Plus, Printer, Ticket, Trash } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { imprimirDocumento } from "../../lib/documentos";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { buscarClientesCadastro } from "../../lib/listas-apoio";
import { CampoEscolhido } from "../../ui/CampoEscolhido";
import { Empty, Field, Input, Modal, Select, Spinner, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { BuscaSelect } from "../itens/comum";
import { dataBRd, useConfigVendas, VendasTabs } from "./comum";
import { fmtDataHora, hojeISO, somaDias } from "../../lib/datas";
import { useDebouncedValor } from "../../lib/debounce";
import { apiNum } from "../../lib/numeros";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import { Destaque } from "../../ui/Sugestao";
import { RECENTES_CLIENTE } from "../../lib/recentes";

type Vale = Schemas["ValeCompra"];

/** Selo das telas que o sistema de referência não mostrou nos prints: desenhadas no padrão de Vendas. */
export const SemPrint = () => (
  <span className="pill-t sem-print" title="Esta tela não aparece nos prints do sistema de referência: foi desenhada no padrão de Vendas">
    sem print
  </span>
);

const SITUACAO = { ativo: "Com saldo", vencido: "Vencido", usado: "Usado", cancelado: "Cancelado" } as const;
/** Situações em que o vale ainda tem saldo: pode ser cancelado ou prorrogado. */
const comSaldo = (v: Vale) => v.situacao === "ativo" || v.situacao === "vencido";
/** Só o vale com validade e saldo pode ser prorrogado (sem validade, ele não vence). */
const prorrogavel = (v: Vale) => !!v.validade && comSaldo(v);
const dataHora = (iso: string) => fmtDataHora(iso);

/** Campo do código do vale na venda: confere o código e mostra o saldo. */
export function ValeCodigo({ valor, onChange, onVale, cliente, erro, disabled }: { valor: string; onChange: (v: string) => void; onVale?: (v: Vale | null) => void; cliente?: string; erro?: string; disabled?: boolean }) {
  const [vale, setVale] = useState<Vale | null>(null);
  const [msg, setMsg] = useState("");
  useEffect(() => {
    const cod = valor.trim();
    if (cod.length < 4) {
      setVale(null);
      setMsg("");
      onVale?.(null);
      return;
    }
    const h = setTimeout(() => {
      api
        .call(api.client.GET("/vales-compra/codigo/{codigo}", { params: { path: { codigo: cod } } }))
        .then((v) => {
          const outro = v.cliente_id && cliente && v.cliente_id !== cliente;
          setVale(v);
          setMsg(v.situacao === "cancelado" ? "Vale cancelado." : v.situacao === "vencido" ? `Vale vencido em ${dataBRd(v.validade)}.` : outro ? "Este vale é de outro cliente." : "");
          onVale?.(v.situacao === "cancelado" || v.situacao === "vencido" || outro ? null : v);
        })
        // QUAL-40: só o 404 é «não encontrado»; sem confirmação (rede, 500) nenhum vale é aplicado, mas a pessoa sabe que deve tentar de novo
        .catch((e) => (setVale(null), setMsg(ehNaoEncontrado(e) ? "Vale não encontrado." : "Não foi possível conferir o vale. Tente de novo."), onVale?.(null)));
    }, 300);
    return () => clearTimeout(h);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- consulta só quando muda o código ou o cliente; onVale vem novo a cada render
  }, [valor, cliente]);
  return (
    <div className="vale-cod">
      <Input value={valor} onChange={(e) => onChange(e.target.value.toUpperCase())} placeholder="VC-XXXXXXXX" aria-label="Código do vale-compra" disabled={disabled} autoComplete="off" />
      {/* A11Y-24: o erro de validação da venda é anunciado como alerta; o resultado da conferência do código («Vale não encontrado.») fica como status */}
      {erro ? <small className="erro-txt" role="alert">{erro}</small> : msg && <small className="erro-txt" role="status">{msg}</small>}
      {!msg && !erro && vale && (
        <small className="muted">
          {vale.cliente_nome ? `Vale de ${vale.cliente_nome}` : "Vale para qualquer pessoa"} · saldo <b className="num">{brl(vale.saldo)}</b>
          {vale.validade && ` · vale até ${dataBRd(vale.validade)}`}
        </small>
      )}
    </div>
  );
}

export function ValesLista() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [sit, setSit] = useState("");
  const [novo, setNovo] = useState(false);
  const [ver, setVer] = useState<string | null>(null);
  const [prorrogar, setProrrogar] = useState<Vale | null>(null);
  const lista = useQuery({
    queryKey: ["/vales-compra", busca, sit],
    queryFn: () => api.call(api.client.GET("/vales-compra", { params: { query: { q: busca || undefined, situacao: (sit || undefined) as Vale["situacao"] | undefined, per_page: 100 } } })),
    placeholderData: keepPreviousData,
  });
  const itens = lista.data?.items ?? [];
  const cancelar = async (v: Vale) => {
    if (!(await confirm(`Cancelar o vale ${v.codigo}?`, `O saldo de ${brl(v.saldo)} será zerado e o vale não poderá mais ser usado. O histórico fica.`, "Cancelar vale", true))) return;
    try {
      await api.call(api.client.POST("/vales-compra/{id}/cancelar", { params: { path: { id: v.id } } }));
      qc.invalidateQueries({ queryKey: ["/vales-compra"] });
      toast(`Vale ${v.codigo} cancelado`);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível cancelar"), "erro");
    }
  };
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>
            Vale-compras <SemPrint />
          </h1>
        </div>
        <div className="actions">
          <Link to="/vendas/devolucoes" className="btn ghost">
            Trocas e devoluções
          </Link>
          {can("vendas.vales.criar") && (
            <button className="btn primary" onClick={() => setNovo(true)} data-testid="novo-vale">
              <Plus className="ic" />
              Novo vale
            </button>
          )}
        </div>
      </div>
      <VendasTabs />
      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar vale-compra" placeholder="Código ou cliente"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/vales-compra", { params: { query: { q: t, situacao: (sit || undefined) as Vale["situacao"] | undefined, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (v) => ({ titulo: `Vale-compra ${v.codigo} · ${v.cliente_nome || "Consumidor"}`, colunas: [{ titulo: "Saldo", valor: brl(v.saldo) }] }),
            abrir: (v) => setVer(v.id),
          }}
        />
        <Select value={sit} onChange={(e) => setSit(e.target.value)} placeholder="Todos" options={Object.entries(SITUACAO).map(([value, label]) => ({ value, label: value === "vencido" ? "Vencidos" : label }))} aria-label="Situação do vale" style={{ width: 160 }} />
      </div>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="os vale-compras"
        vazio={itens.length === 0 ? <Empty icon={<Ticket className="ic" />} title="Nenhum vale-compra" text="O vale nasce numa devolução ou numa troca, ou pode ser emitido avulso para um cliente ou para qualquer pessoa." /> : null}
      >
        <>
          <TabelaResponsiva rotulo="Vale-compras" className="table-wrap reveal"><table>
              <thead>
                <tr>
                  <th>Código</th>
                  <th>Cliente</th>
                  <th>Origem</th>
                  <th>Situação</th>
                  <th>Criado em</th>
                  <th>Validade</th>
                  <th className="r">Valor</th>
                  <th className="r">Saldo</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((v, k) => (
                  <tr key={v.id} style={{ ["--i" as string]: k }} {...linhaClicavel(() => setVer(v.id))} data-testid="linha-vale">
                    <td className="mono"><CelulaAbrir aoAbrir={() => setVer(v.id)}>{v.codigo}</CelulaAbrir></td>
                    <td>{v.cliente_nome || <span className="muted">Qualquer pessoa</span>}</td>
                    <td>{v.origem === "devolucao" ? `Devolução nº ${v.devolucao_codigo ?? ""}` : v.origem === "fidelidade" ? "Pontos de fidelidade" : "Avulso"}</td>
                    <td>
                      <span className={`pill-t vale-${v.situacao}`}>{SITUACAO[v.situacao]}</span>
                    </td>
                    <td>{dataHora(v.criado_em)}</td>
                    <td data-testid="vale-validade">{v.validade ? dataBRd(v.validade) : <span className="muted">Não vence</span>}</td>
                    <td className="r num">{brl(v.valor_inicial)}</td>
                    <td className="r num">
                      <b>{brl(v.saldo)}</b>
                    </td>
                    <td>
                      <div className="row-act">
                        {can("vendas.vales.editar") && prorrogavel(v) && (
                          <button className="icon-btn" onClick={() => setProrrogar(v)} aria-label={`Prorrogar vale ${v.codigo}`} title="Prorrogar validade">
                            <CalendarPlus className="ic" />
                          </button>
                        )}
                        {can("vendas.vales.editar") && comSaldo(v) && (
                          <button className="icon-btn" onClick={() => cancelar(v)} aria-label={`Cancelar vale ${v.codigo}`}>
                            <Trash className="ic" />
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table></TabelaResponsiva>
          <RodapePaginacao total={lista.data?.total ?? 0} nome="vale" plural="vales" extra={<>saldo ativo <b className="num">{brl(lista.data?.saldo_total)}</b></>} botoes={false} />
        </>
      </CorpoDaLista>
      <NovoVale open={novo} onClose={() => setNovo(false)} />
      <VerVale id={ver} onClose={() => setVer(null)} onProrrogar={can("vendas.vales.editar") ? setProrrogar : undefined} />
      <ProrrogarVale vale={prorrogar} onClose={() => setProrrogar(null)} />
      {node}
    </>
  );
}

function NovoVale({ open, onClose }: { open: boolean; onClose: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [cliente, setCliente] = useState<{ id: string; nome: string } | null>(null);
  const [valor, setValor] = useState("");
  const [obs, setObs] = useState("");
  const [validade, setValidade] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  // erro-silencioso: só o prazo padrão da dica do campo «Validade»; sem ele a dica diz «Vazio = não vence» e quem grava recebe o prazo do servidor
  const cfg = useConfigVendas();
  const prazo = cfg.data?.vale_validade_dias ?? 0;
  useEffect(() => {
    if (open) (setCliente(null), setValor(""), setObs(""), setValidade(""), setErros({}));
  }, [open]);
  const salvar = async () => {
    setSalvando(true);
    try {
      const v = await api.call(api.client.POST("/vales-compra", { body: { cliente_id: cliente?.id, valor: apiNum(valor), observacao: obs, validade: validade || undefined } }));
      qc.invalidateQueries({ queryKey: ["/vales-compra"] });
      toast(`Vale ${v.codigo} emitido · ${brl(v.saldo)}`);
      onClose();
    } catch (e) {
      if (e instanceof ApiError && temErrosDeCampo(e)) setErros(e.fields);
      else toast(msgErroSimples(e, "Não foi possível emitir o vale"), "erro");
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Novo vale-compra"
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="emitir-vale">
            <Check className="ic" />
            Emitir vale
          </button>
        </>
      }
    >
      <p className="muted" style={{ marginTop: 0 }}>
        <SemPrint /> Formulário desenhado no padrão de Vendas: o vale avulso vale para um cliente ou para qualquer pessoa e vira forma de pagamento na venda.
      </p>
      <div className="fgrid">
        <Field como="div" label="Cliente" hint="Vazio = qualquer pessoa pode usar" span={2}>
          {cliente ? (
            <CampoEscolhido nome={cliente.nome} campo="Cliente do vale" rotulo="Limpar cliente" onLimpar={() => setCliente(null)} />
          ) : (
            <BuscaSelect label="Cliente" placeholder="Digite para buscar (ou deixe vazio)" buscar={buscarClientesCadastro} recentes={RECENTES_CLIENTE} render={(p, q) => <Destaque texto={p.nome} q={q} />} onPick={(p) => setCliente({ id: p.id, nome: p.nome })} />
          )}
        </Field>
        <Field label="Valor" req error={erros.valor}>
          <Input className="num" inputMode="decimal" value={valor} onChange={(e) => setValor(e.target.value)} aria-label="Valor do vale" placeholder="0,00" />
        </Field>
        <Field label="Validade" error={erros.validade} hint={prazo > 0 ? `Vazio = ${prazo} dias (${dataBRd(somaDias(hojeISO(), prazo))})` : "Vazio = não vence"}>
          <Input type="date" min={hojeISO()} value={validade} onChange={(e) => setValidade(e.target.value)} aria-label="Validade do vale" />
        </Field>
        <Field label="Observação" span={2}>
          <input value={obs} onChange={(e) => setObs(e.target.value)} maxLength={200} aria-label="Observação do vale" />
        </Field>
      </div>
    </Modal>
  );
}

/** Imprime o comprovante do vale: A4 ou cupom térmico de 80 mm (mesma tela de impressão das vendas). */
export function BotoesComprovanteVale({ id }: { id: string }) {
  return (
    <>
      <button className="btn" onClick={() => imprimirDocumento(`/imprimir/vale?id=${id}`)} data-testid="imprimir-vale">
        <Printer className="ic" />
        Imprimir comprovante (A4)
      </button>
      <button className="btn" onClick={() => imprimirDocumento(`/imprimir/vale?id=${id}&formato=cupom`)} data-testid="imprimir-vale-cupom">
        <Printer className="ic" />
        Imprimir cupom (80 mm)
      </button>
    </>
  );
}

function VerVale({ id, onClose, onProrrogar }: { id: string | null; onClose: () => void; onProrrogar?: (v: Vale) => void }) {
  const d = useQuery({ queryKey: ["/vales-compra", id], queryFn: () => api.call(api.client.GET("/vales-compra/{id}", { params: { path: { id: id! } } })), enabled: !!id });
  const v = d.data;
  const TIPO = { credito: "Crédito", uso: "Uso na venda", estorno_uso: "Saldo devolvido", cancelamento: "Cancelamento" } as const;
  return (
    <Modal open={!!id} onClose={onClose} title={v ? `Vale ${v.codigo}` : "Vale-compra"} wide>
      {erroDoDetalhe(d) ? (
        <ErroCarregar q={d} oque="o vale-compra" />
      ) : d.isError && !v ? (
        <Empty title="Vale-compra não encontrado" />
      ) : !v ? (
        <Spinner />
      ) : (
        <>
          <div className="fgrid g4">
            <Field label="Cliente">
              <input value={v.cliente_nome || "Qualquer pessoa"} readOnly />
            </Field>
            <Field label="Valor inicial">
              <input className="num" value={brl(v.valor_inicial)} readOnly />
            </Field>
            <Field label="Saldo">
              <input className="num" value={brl(v.saldo)} readOnly aria-label="Saldo do vale" />
            </Field>
            <Field label="Situação">
              <input value={SITUACAO[v.situacao]} readOnly />
            </Field>
            <Field label="Validade" como="div">
              <div className="inbtn">
                <input value={v.validade ? dataBRd(v.validade) : "Não vence"} readOnly aria-label="Validade do vale" />
                {onProrrogar && prorrogavel(v) && (
                  <button className="btn" onClick={() => onProrrogar(v)} data-testid="prorrogar-vale">
                    <CalendarPlus className="ic" />
                    Prorrogar
                  </button>
                )}
              </div>
            </Field>
          </div>
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap", margin: "12px 0" }}>
            <BotoesComprovanteVale id={v.id} />
          </div>
          <h3>Histórico</h3>
          <TabelaResponsiva rotulo="Histórico" className="table-wrap"><table>
              <thead>
                <tr>
                  <th>Quando</th>
                  <th>Movimento</th>
                  <th>Venda</th>
                  <th className="r">Valor</th>
                  <th className="r">Saldo depois</th>
                </tr>
              </thead>
              <tbody>
                {v.movimentos.map((m) => (
                  <tr key={m.id}>
                    <td>{dataHora(m.criado_em)}</td>
                    <td>{TIPO[m.tipo]}</td>
                    <td>{m.pedido_numero ? `nº ${m.pedido_numero}` : m.observacao || "—"}</td>
                    <td className="r num">{brl(m.valor)}</td>
                    <td className="r num">{brl(m.saldo_apos)}</td>
                  </tr>
                ))}
              </tbody>
            </table></TabelaResponsiva>
        </>
      )}
    </Modal>
  );
}

/** Prorrogar a validade (VALE-03): a nova data precisa ser depois de hoje; o vale vencido volta a pagar vendas com o mesmo saldo. */
function ProrrogarVale({ vale, onClose }: { vale: Vale | null; onClose: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [data, setData] = useState("");
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);
  // a data nova vem depois de hoje e, com o vale em dia, depois da validade atual (prorrogar não encurta)
  const amanha = somaDias(hojeISO(), 1);
  const minimo = vale?.validade && vale.situacao !== "vencido" && vale.validade >= amanha ? somaDias(vale.validade, 1) : amanha;
  useEffect(() => {
    if (vale) (setData(""), setErro(""));
  }, [vale]);
  const salvar = async () => {
    if (!vale) return;
    setSalvando(true);
    try {
      const v = await api.call(api.client.POST("/vales-compra/{id}/prorrogar", { params: { path: { id: vale.id } }, body: { validade: data } }));
      qc.invalidateQueries({ queryKey: ["/vales-compra"] });
      toast(`Vale ${v.codigo} vale até ${dataBRd(v.validade)}`);
      onClose();
    } catch (e) {
      if (e instanceof ApiError && e.fields.validade) setErro(e.fields.validade);
      else toast(msgErroSimples(e, "Não foi possível prorrogar o vale"), "erro");
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Modal
      open={!!vale}
      onClose={onClose}
      title={vale ? `Prorrogar vale ${vale.codigo}` : "Prorrogar vale"}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={salvar} disabled={salvando || !data} data-testid="confirmar-prorrogar">
            <Check className="ic" />
            Prorrogar
          </button>
        </>
      }
    >
      {vale && (
        <>
          <p className="muted" style={{ marginTop: 0 }}>
            {vale.situacao === "vencido" ? `Venceu em ${dataBRd(vale.validade)}.` : `Vale até ${dataBRd(vale.validade)}; a nova data precisa ser depois dela.`} O saldo de{" "}
            <b className="num">{brl(vale.saldo)}</b> continua o mesmo.
          </p>
          <div className="fgrid">
            <Field label="Nova validade" req error={erro}>
              <Input type="date" min={minimo} value={data} onChange={(e) => setData(e.target.value)} aria-label="Nova validade do vale" />
            </Field>
          </div>
        </>
      )}
    </Modal>
  );
}
