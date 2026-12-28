import { msgErro, msgErroCampo, temErrosDeCampo } from "../../lib/erro";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, CreditCard, Gear, Link as LinkIcon, UploadSimple, Warning } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { createContext, useContext, useState } from "react";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { brl, dataHoraBR, digits, plural } from "../../lib/format";
import { capitalizar } from "../../lib/datas";
import { api, useCan } from "../../lib/session";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Button, Empty, Field, Input, Modal, Select, Spinner, Switch, Tabs, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { dataBRd, FinTabs, naMaquininha, OQUE, useFinContas, useFinPlano } from "./comum";
import { BotoesPagina } from "../../ui/Paginacao";
import { PendenciasLink } from "./LinkMercadoPago";
import { PendenciasPoint } from "./MaquininhaPoint";
import { ComMicrofone } from "../../ui/Microfone";
import { SelectBusca } from "../../ui/SelectBusca";

// CON-01: conciliação de cartões (Stone, Cielo, Rede, Getnet e PagSeguro). Importa o arquivo da adquirente (ou busca pela API da Central), casa cada parcela com a conta a
// receber de cartão, mostra a taxa cobrada contra a esperada e casa o repasse com a linha do extrato do banco, baixando as contas a
// receber com a taxa como despesa. O casamento com o extrato é o mesmo da Conciliação bancária (propostas e lote da OE-14).

/** Adquirentes que o Nitrous concilia: o texto de cada uma (código do estabelecimento, de onde vem o arquivo, formatos aceitos). */
type Adq = { id: string; nome: string; origem: string; formato: string; aceita: string; semArquivo?: boolean };
const ADQS: Adq[] = [
  { id: "stone", nome: "Stone", origem: "baixado no Portal Stone ou pela API", formato: "XML, também em .gz", aceita: ".xml,.gz,application/xml,text/xml,application/gzip" },
  { id: "cielo", nome: "Cielo", origem: "o Extrato Eletrônico versão 15 baixado no portal da Cielo (vendas 03 e pagamentos 04)", formato: "texto, também em .gz", aceita: "" },
  { id: "pagseguro", nome: "PagSeguro", origem: "o Extrato Eletrônico EDI do PagBank (resposta JSON da API: movimento transacional, financeiro e cashouts), baixado com o número do estabelecimento e o token do EDI", formato: "JSON, também em .gz", aceita: ".json,.gz,application/json,application/gzip" },
  { id: "rede", nome: "Rede", origem: "o Extrato Eletrônico da Rede (vendas no crédito EEVC, no débito EEVD e o financeiro EEFI), recebido pela VAN ou pelo portal da Rede", formato: "texto, também em .gz", aceita: "" },
  { id: "getnet", nome: "Getnet", origem: "o Extrato Eletrônico da Getnet (layout V10, arquivo único de vendas e pagamentos), recebido na caixa postal da Getnet", formato: "texto, também em .gz", aceita: "" },
  { id: "mercadopago_point", nome: "Mercado Pago Point", origem: "registrado automaticamente quando a cobrança é aprovada na maquininha", formato: "sem arquivo", aceita: "", semArquivo: true },
];
const AdqCtx = createContext<Adq>(ADQS[0]);
const useAdq = () => useContext(AdqCtx);

type Parcela = Schemas["ParcelaAdquirente"];
type Repasse = Schemas["RepasseAdquirente"];

type Aba = "parcelas" | "repasses" | "arquivos";

const SITUACAO_PARCELA: Record<string, { rotulo: string; cor: string }> = {
  prevista: { rotulo: "A receber", cor: "sit-azul" },
  paga: { rotulo: "Paga", cor: "sit-verde" },
  cancelada: { rotulo: "Cancelada", cor: "sit-vermelho" },
  chargeback: { rotulo: "Chargeback", cor: "sit-vermelho" },
};

const COMO: Record<string, string> = { nsu: "pelo NSU", autorizacao: "pela autorização", valor_data: "por valor e data", manual: "manual" };
const METODO: Record<string, string> = { credito: "Crédito", debito: "Débito", voucher: "Voucher", pix: "Pix", boleto: "Boleto", outro: "Outro", "": "" };

/** Envia o arquivo (multipart) para a importação. */
async function enviarArquivo(adq: string, arquivo: File): Promise<Schemas["ImportacaoAdquirente"]> {
  return api.upload<Schemas["ImportacaoAdquirente"]>(`/financeiro/cartoes/adquirentes/${adq}/arquivo`, arquivo, arquivo.name);
}

const numero = (s: string | undefined) => Number(s || 0);

function useInvalidar() {
  const qc = useQueryClient();
  return () => Promise.all(["cartoes-resumo", "cartoes-parcelas", "cartoes-repasses", "cartoes-arquivos", "cartoes-config", "fin-extratos"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
}

export function CartoesConciliacao() {
  const [adqId, setAdqId] = useState(ADQS[0].id);
  const adq = ADQS.find((a) => a.id === adqId) ?? ADQS[0];
  const can = useCan();
  // Mercado Pago Point só aparece com a maquininha ligada ou quando já há vendas dela: desligada, a tela é a de sempre
  // erro-silencioso: sem a resposta a opção só não aparece
  const estado = useQuery({ queryKey: ["mp-estado"], queryFn: () => api.call(api.client.GET("/financeiro/mercado-pago")), enabled: can("integracoes.ver"), staleTime: 30_000 });
  // erro-silencioso: idem
  const vendasPoint = useQuery({
    queryKey: ["cartoes-arquivos", "mercadopago_point"],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/adquirentes/{adquirente}/arquivos", { params: { path: { adquirente: "mercadopago_point" }, query: {} } })),
    staleTime: 30_000,
  });
  const comPoint = !!estado.data?.point_ativo || !!vendasPoint.data?.length;
  const opcoes = ADQS.filter((a) => a.id !== "mercadopago_point" || comPoint);
  // key: ao trocar de adquirente a tela recomeça (filtros, páginas e abas não valem para a outra)
  return (
    <AdqCtx.Provider value={adq}>
      <CartoesPagina key={adq.id} onTrocar={setAdqId} opcoes={opcoes} />
    </AdqCtx.Provider>
  );
}

function CartoesPagina({ onTrocar, opcoes }: { onTrocar: (id: string) => void; opcoes: Adq[] }) {
  const { id: ADQ, nome: ADQ_NOME, semArquivo } = useAdq();
  const can = useCan();
  const toast = useToast();
  const invalidar = useInvalidar();
  const registrosPorPagina = useRegistrosPorPagina();
  const [aba, setAba] = useState<Aba>("parcelas");
  const [importar, setImportar] = useState(false);
  const [config, setConfig] = useState(false);
  const [vincular, setVincular] = useState<Parcela | null>(null);
  const [conciliar, setConciliar] = useState<Repasse | null>(null);
  const [ocupado, setOcupado] = useState("");
  const [fSituacao, setFSituacao] = useState("");
  const [fConta, setFConta] = useState("");
  const [fConc, setFConc] = useState("");
  const [fDiv, setFDiv] = useState(false);
  const [fRev, setFRev] = useState(false);
  const [fQ, setFQ] = useState("");
  const [fDe, setFDe] = useState("");
  const [fAte, setFAte] = useState("");
  const [pageP, setPageP] = useState(1);
  const [pageR, setPageR] = useState(1);
  const [fRep, setFRep] = useState("");
  const podeAcao = can("financeiro.baixar");

  const resumo = useQuery({ queryKey: ["cartoes-resumo", ADQ], queryFn: () => api.call(api.client.GET("/financeiro/cartoes/adquirentes/{adquirente}/resumo", { params: { path: { adquirente: ADQ }, query: {} } })) });
  const cfg = useQuery({ queryKey: ["cartoes-config", ADQ], queryFn: () => api.call(api.client.GET("/financeiro/cartoes/adquirentes/{adquirente}/config", { params: { path: { adquirente: ADQ }, query: {} } })) });
  const filtroP = {
    adquirente: ADQ,
    situacao: (fSituacao || undefined) as Parcela["situacao"] | undefined,
    conta: (fConta || undefined) as "casada" | "sem_conta" | undefined,
    conciliacao: (fConc || undefined) as "pendente" | "conciliada" | undefined,
    divergentes: fDiv || undefined,
    revisar: fRev || undefined,
    q: fQ || undefined,
    de: fDe || undefined,
    ate: fAte || undefined,
    page: pageP,
    per_page: registrosPorPagina,
  };
  const parcelas = useQuery({
    queryKey: ["cartoes-parcelas", filtroP],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/parcelas", { params: { query: filtroP } })),
    placeholderData: keepPreviousData,
    enabled: aba === "parcelas",
  });
  const repasses = useQuery({
    queryKey: ["cartoes-repasses", ADQ, fRep, pageR, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/repasses", { params: { query: { adquirente: ADQ, situacao: (fRep || undefined) as "pendente" | "conciliado" | undefined, page: pageR, per_page: registrosPorPagina } } })),
    placeholderData: keepPreviousData,
    enabled: aba === "repasses",
  });
  const arquivos = useQuery({
    queryKey: ["cartoes-arquivos", ADQ],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/adquirentes/{adquirente}/arquivos", { params: { path: { adquirente: ADQ }, query: {} } })),
    enabled: aba === "arquivos",
  });

  const r = resumo.data;
  const c = cfg.data;
  const filtrar = (f: { situacao?: string; conta?: string; conc?: string; div?: boolean; rev?: boolean }) => {
    setAba("parcelas");
    setFSituacao(f.situacao ?? "");
    setFConta(f.conta ?? "");
    setFConc(f.conc ?? "");
    setFDiv(!!f.div);
    setFRev(!!f.rev);
    setPageP(1);
  };

  async function sincronizar() {
    setOcupado("sync");
    try {
      const x = await api.call(api.client.POST("/financeiro/cartoes/adquirentes/{adquirente}/sincronizar", { params: { path: { adquirente: ADQ } }, body: {} }));
      toast(x.mensagem);
      await invalidar();
    } catch (e) {
      toast(msgErro(e, `Não foi possível buscar na ${ADQ_NOME}.`), "erro");
    } finally {
      setOcupado("");
    }
  }
  async function reprocessar() {
    setOcupado("reproc");
    try {
      const x = await api.call(api.client.POST("/financeiro/cartoes/adquirentes/{adquirente}/reprocessar", { params: { path: { adquirente: ADQ }, query: {} } }));
      toast(x.mensagem);
      await invalidar();
    } catch (e) {
      toast(msgErro(e), "erro");
    } finally {
      setOcupado("");
    }
  }
  async function conciliarTodos() {
    setOcupado("lote");
    try {
      const x = await api.call(api.client.POST("/financeiro/cartoes/adquirentes/{adquirente}/repasses/conciliar", { params: { path: { adquirente: ADQ }, query: {} } }));
      toast(`${x.conciliados} ${plural(x.conciliados, "repasse conciliado", "repasses conciliados")}${x.falhas ? ` · ${x.falhas} com problema` : ""}${x.pulados ? ` · ${x.pulados} sem linha única no extrato` : ""}.`, x.falhas ? "erro" : undefined);
      await invalidar();
    } catch (e) {
      toast(msgErro(e), "erro");
    } finally {
      setOcupado("");
    }
  }

  const cartoes: { chave: string; rotulo: string; valor: string; nota: string; cor: string; on: boolean; ao: () => void }[] = r
    ? [
        { chave: "a-receber", rotulo: "A receber da " + ADQ_NOME, valor: brl(r.a_receber_liquido), nota: `${r.a_receber_qtd} ${plural(r.a_receber_qtd, "parcela", "parcelas")}, líquido`, cor: "azul", on: aba === "parcelas" && fSituacao === "prevista", ao: () => filtrar({ situacao: "prevista" }) },
        { chave: "sem-baixa", rotulo: "Pagas, sem baixa", valor: brl(r.pagas_sem_baixa_liquido), nota: `${r.pagas_sem_baixa_qtd} ${plural(r.pagas_sem_baixa_qtd, "parcela aguardando", "parcelas aguardando")} do extrato`, cor: "laranja", on: aba === "parcelas" && fSituacao === "paga" && fConc === "pendente", ao: () => filtrar({ situacao: "paga", conc: "pendente" }) },
        { chave: "sem-conta", rotulo: "Sem conta a receber", valor: String(r.sem_conta_qtd), nota: "parcelas para vincular", cor: r.sem_conta_qtd ? "vermelho" : "neutro", on: aba === "parcelas" && fConta === "sem_conta", ao: () => filtrar({ conta: "sem_conta" }) },
        { chave: "divergentes", rotulo: "Taxa diferente da esperada", valor: String(r.divergentes_qtd), nota: r.divergentes_qtd ? `${brl(r.divergentes_excesso)} a mais` : `taxas do mês: ${brl(r.taxas_mes)}`, cor: r.divergentes_qtd ? "vermelho" : "verde", on: aba === "parcelas" && fDiv, ao: () => filtrar({ div: true }) },
        ...(r.revisar_qtd ? [{ chave: "revisar", rotulo: "Alteradas após o pagamento", valor: String(r.revisar_qtd), nota: "parcelas para conferir", cor: "laranja", on: aba === "parcelas" && fRev, ao: () => filtrar({ rev: true }) }] : []),
        { chave: "repasses", rotulo: "Repasses sem extrato", valor: brl(r.repasses_pendentes_valor), nota: `${r.repasses_pendentes_qtd} ${plural(r.repasses_pendentes_qtd, "depósito", "depósitos")}`, cor: "neutro", on: aba === "repasses" && fRep === "pendente", ao: () => (setAba("repasses"), setFRep("pendente"), setPageR(1)) },
      ]
    : [];

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Conciliação de cartões</h1>
        </div>
        <div className="actions">
          <Select value={ADQ} onChange={(e) => onTrocar(e.target.value)} options={opcoes.map((a) => ({ value: a.id, label: a.nome }))} aria-label="Adquirente" data-testid="cartoes-adquirente" />
          {c?.conectada && podeAcao && (
            <Button onClick={sincronizar} carregando={ocupado === "sync"} data-testid="cartoes-sincronizar">
              <ArrowsClockwise className="ic" />
              Buscar na {ADQ_NOME}
            </Button>
          )}
          {podeAcao && (
            <Button className="ghost" onClick={() => setConfig(true)} data-testid="cartoes-config" aria-label="Configurar a conciliação de cartões">
              <Gear className="ic" />
              Configurar
            </Button>
          )}
          {podeAcao && !semArquivo && (
            <Button className="primary" onClick={() => setImportar(true)} data-testid="cartoes-importar">
              <UploadSimple className="ic" />
              Importar arquivo
            </Button>
          )}
        </div>
      </div>
      <FinTabs />
      <PendenciasPoint />
      <PendenciasLink />
      <div className="fin-banner reveal">
        <CreditCard className="ic" />
        <div>
          <b>{semArquivo ? "Vendas da maquininha Point:" : `Arquivo de conciliação da ${ADQ_NOME}, uma única vez:`}</b>{" "}
          {semArquivo ? "cada cobrança aprovada é registrada automaticamente, já vinculada à conta a receber; o repasse é conciliado com o extrato." : "o Nitrous concilia cada parcela com a conta a receber de cartão, confere a taxa e concilia o repasse com o extrato do banco."}{" "}
          {!c?.conectada && !semArquivo && (
            <>
              Para a busca diária automática, conecte a {ADQ_NOME} na <Link to="/configuracoes/integracoes">Central de integrações</Link>.
            </>
          )}{" "}
          Já importa o extrato do banco em <Link to="/financeiro/conciliacao">Conciliação bancária</Link>.
        </div>
      </div>
      {c && !c.conta_bancaria_id && podeAcao && (
        <div className="note warn" role="status" data-testid="cartoes-sem-conta">
          <Warning className="ic" />
          <div>
            Selecione a conta bancária onde a {ADQ_NOME} deposita para conciliar os repasses com o extrato.{" "}
            <button className="link" onClick={() => setConfig(true)}>
              Configurar agora
            </button>
          </div>
        </div>
      )}
      {/* UX-26: sem o resumo os cartões sumiam calados; sem a configuração, «Configurar» não abria e a conexão parecia desligada */}
      <ErroOpcoes q={resumo} oque="o resumo da conciliação de cartões" />
      <ErroOpcoes q={cfg} oque="a configuração da conciliação de cartões" />
      <div className="fin-cards reveal" data-testid="cartoes-resumo">
        {resumo.isLoading && <Spinner />}
        {cartoes.map((x) => (
          <button key={x.chave} className={`fin-card ${x.cor} ${x.on ? "on" : ""}`} onClick={x.ao} aria-pressed={x.on} data-testid={`cartoes-card-${x.chave}`}>
            <div className="tx">
              <span>{x.rotulo}</span>
              <b className="num">{x.valor}</b>
              <small>{x.nota}</small>
            </div>
          </button>
        ))}
      </div>
      <Tabs
        className="reveal"
        value={aba}
        onChange={setAba}
        items={[
          { value: "parcelas", label: "Parcelas" },
          { value: "repasses", label: "Repasses", count: r?.repasses_pendentes_qtd || undefined },
          { value: "arquivos", label: "Arquivos importados" },
        ]}
      />
      {aba === "parcelas" && (
        <>
          <section className="fin-busca reveal">
            <div className="fgrid g4">
              <Field label="Situação">
                <Select
                  value={fSituacao}
                  onChange={(e) => (setFSituacao(e.target.value), setPageP(1))}
                  placeholder="Todas"
                  options={Object.entries(SITUACAO_PARCELA).map(([value, x]) => ({ value, label: x.rotulo }))}
                  data-testid="cartoes-f-situacao"
                />
              </Field>
              <Field label="Conta a receber">
                <Select value={fConta} onChange={(e) => (setFConta(e.target.value), setPageP(1))} placeholder="Todas" options={[{ value: "casada", label: "Conciliada" }, { value: "sem_conta", label: "Sem conta" }]} />
              </Field>
              <Field label="Conciliação">
                <Select value={fConc} onChange={(e) => (setFConc(e.target.value), setPageP(1))} placeholder="Todas" options={[{ value: "pendente", label: "Sem baixa" }, { value: "conciliada", label: "Baixada pelo repasse" }]} />
              </Field>
              <Field como="div" label="NSU, autorização ou pedido">
                <ComMicrofone aoTexto={(t) => (setFQ(t), setPageP(1))}>
                  <Input aria-label="NSU, autorização ou pedido" value={fQ} onChange={(e) => (setFQ(e.target.value), setPageP(1))} placeholder="Buscar" data-testid="cartoes-f-q" />
                </ComMicrofone>
              </Field>
              <Field label="Data de">
                <Input type="date" value={fDe} onChange={(e) => (setFDe(e.target.value), setPageP(1))} />
              </Field>
              <Field label="até">
                <Input type="date" value={fAte} onChange={(e) => (setFAte(e.target.value), setPageP(1))} />
              </Field>
              <Field label="Só taxa divergente">
                <Switch checked={fDiv} onChange={(v) => (setFDiv(v), setPageP(1))} label="Só taxa divergente" />
              </Field>
            </div>
          </section>
          <AvisoAtualizar q={parcelas} />
          {estadoDaLista(parcelas, false) === "erro" ? <ErroCarregar q={parcelas} oque="as parcelas" /> : <TabelaParcelas dados={parcelas.data} carregando={parcelas.isLoading} page={pageP} setPage={setPageP} porPagina={registrosPorPagina} podeAcao={podeAcao} onVincular={setVincular} onImportar={() => setImportar(true)} />}
        </>
      )}
      {aba === "repasses" && (
        <>
          <section className="fin-busca reveal">
            <div className="fgrid g4">
              <Field label="Situação">
                <Select value={fRep} onChange={(e) => (setFRep(e.target.value), setPageR(1))} placeholder="Todos" options={[{ value: "pendente", label: "Sem extrato" }, { value: "conciliado", label: "Conciliados" }]} data-testid="cartoes-f-repasse" />
              </Field>
            </div>
            {podeAcao && (
              <div className="acts">
                <Button onClick={reprocessar} carregando={ocupado === "reproc"} data-testid="cartoes-reprocessar">
                  Conciliar novamente com as contas
                </Button>
                <Button className="primary" onClick={conciliarTodos} carregando={ocupado === "lote"} data-testid="cartoes-conciliar-todos">
                  Conciliar todos os prontos
                </Button>
              </div>
            )}
          </section>
          <AvisoAtualizar q={repasses} />
          {estadoDaLista(repasses, false) === "erro" ? <ErroCarregar q={repasses} oque="os repasses" /> : <TabelaRepasses dados={repasses.data} carregando={repasses.isLoading} page={pageR} setPage={setPageR} porPagina={registrosPorPagina} podeAcao={podeAcao} onConciliar={setConciliar} />}
        </>
      )}
      {aba === "arquivos" && (
        <CorpoDaLista
          q={arquivos}
          oque="os arquivos"
          vazio={!arquivos.data?.length ? <Empty icon={<UploadSimple className="ic" />} title="Nenhum arquivo importado" text={`Importe o arquivo de conciliação da ${ADQ_NOME} para começar.`} /> : null}
        >
          <TabelaResponsiva rotulo="Arquivos importados" className="table-wrap reveal" colunas={[{ id: "ref", label: "Dia", prioridade: 1 }, { id: "nome", label: "Arquivo", prioridade: 1 }, { id: "vendas", label: "Vendas", prioridade: 2 }, { id: "novas", label: "Novas", prioridade: 2 }, { id: "rep", label: "Repasses", prioridade: 3 }, { id: "quem", label: "Importado", prioridade: 2 }]}>
            <table data-testid="cartoes-arquivos">
              <thead>
                <tr>
                  <th>Dia</th>
                  <th>Arquivo</th>
                  <th className="r">Vendas</th>
                  <th className="r">Novas</th>
                  <th className="r">Repasses</th>
                  <th>Importado</th>
                </tr>
              </thead>
              <tbody>
                {(arquivos.data ?? []).map((a) => (
                  <tr key={a.id}>
                    <td className="num">{dataBRd(a.data_referencia)}</td>
                    <td>
                      <div className="cell-name">
                        <b>{a.nome}</b>
                        <small>{a.origem === "api" ? `Pela API da ${ADQ_NOME}` : "Arquivo enviado"}</small>
                      </div>
                    </td>
                    <td className="r num">{a.transacoes}</td>
                    <td className="r num">{a.novas}</td>
                    <td className="r num">{a.pagamentos}</td>
                    <td>
                      <div className="cell-name">
                        <b>{a.importado_por}</b>
                        <small>{dataHoraBR(a.criado_em)}</small>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
        </CorpoDaLista>
      )}
      {importar && <ImportarModal onClose={() => setImportar(false)} onFeito={invalidar} />}
      {config && c && <ConfigModal inicial={c} onClose={() => setConfig(false)} onFeito={invalidar} />}
      {vincular && <VincularModal parcela={vincular} onClose={() => setVincular(null)} onFeito={invalidar} />}
      {conciliar && <ConciliarModal repasse={conciliar} onClose={() => setConciliar(null)} onFeito={invalidar} />}
    </>
  );
}

function Rodape({ total, page, setPage, porPagina }: { total: number; page: number; setPage: (n: number) => void; porPagina: number }) {
  return (
    <div className="tbl-foot">
      <span>Registros · {total} no total</span>
      <div className="actions">
        <BotoesPagina pagina={page} total={total} tamanho={porPagina} paginar={setPage} botaoClasse="btn ghost" meio={<span>Página {page}</span>} />
      </div>
    </div>
  );
}

function TabelaParcelas({ dados, carregando, page, setPage, porPagina, podeAcao, onVincular, onImportar }: { dados?: Schemas["PaginaParcelasAdquirente"]; carregando: boolean; page: number; setPage: (n: number) => void; porPagina: number; podeAcao: boolean; onVincular: (p: Parcela) => void; onImportar: () => void }) {
  const { nome: ADQ_NOME, semArquivo } = useAdq();
  const toast = useToast();
  const invalidar = useInvalidar();
  if (carregando) return <Spinner />;
  const itens = dados?.items ?? [];
  if (itens.length === 0)
    return (
      <Empty
        icon={<CreditCard className="ic" />}
        title="Nenhuma parcela encontrada"
        text={semArquivo ? "As vendas aparecem quando uma cobrança na maquininha é aprovada." : `Importe o arquivo de conciliação da ${ADQ_NOME} (ou limpe os filtros) para ver as vendas, as taxas e os repasses.`}
        action={
          podeAcao && !semArquivo && (
            <button className="btn primary" onClick={onImportar}>
              <UploadSimple className="ic" />
              Importar arquivo
            </button>
          )
        }
      />
    );
  const soltar = async (p: Parcela) => {
    try {
      await api.call(api.client.POST("/financeiro/cartoes/parcelas/{id}/desvincular", { params: { path: { id: p.id } } }));
      toast("Parcela desvinculada da conta a receber.");
      await invalidar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const revisar = async (p: Parcela) => {
    try {
      await api.call(api.client.POST("/financeiro/cartoes/parcelas/{id}/revisada", { params: { path: { id: p.id } } }));
      toast("Parcela marcada como revisada.");
      await invalidar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  return (
    <>
      <TabelaResponsiva rotulo="Parcelas"
        className="table-wrap reveal"
        colunas={[
          { id: "venda", label: "Venda", prioridade: 1 },
          { id: "parcela", label: "Parcela", prioridade: 2 },
          { id: "bruto", label: "Bruto", prioridade: 2 },
          { id: "taxa", label: "Taxa", prioridade: 1 },
          { id: "liquido", label: "Líquido", prioridade: 1 },
          { id: "data", label: "Data", prioridade: 2 },
          { id: "situacao", label: "Situação", prioridade: 1 },
          { id: "conta", label: "Conta a receber", prioridade: 1 },
        ]}
      >
        <table data-testid="cartoes-parcelas">
          <thead>
            <tr>
              <th>Venda</th>
              <th>Parcela</th>
              <th className="r">Bruto</th>
              <th className="r">Taxa</th>
              <th className="r">Líquido</th>
              <th>Data</th>
              <th>Situação</th>
              <th>Conta a receber</th>
            </tr>
          </thead>
          <tbody>
            {itens.map((p, k) => {
              const s = SITUACAO_PARCELA[p.situacao] ?? { rotulo: p.situacao, cor: "sit-azul" };
              return (
                <tr key={p.id} style={{ ["--i" as string]: k }} data-testid="cartoes-linha-parcela" data-nsu={p.nsu}>
                  <td>
                    <div className="cell-name">
                      <b className="num">{p.nsu}</b>
                      <small>
                        {[p.bandeira, METODO[p.metodo], p.autorizacao && `aut. ${p.autorizacao}`].filter(Boolean).join(" · ")}
                      </small>
                    </div>
                  </td>
                  <td className="num">
                    {p.numero}/{p.num_parcelas}
                  </td>
                  <td className="r num">{brl(p.valor_bruto)}</td>
                  <td className="r num">
                    {brl(numero(p.taxa_mdr) + numero(p.taxa_antecipacao))}
                    <small className="muted" style={{ display: "block" }}>
                      {p.taxa_pct ? `${p.taxa_pct}%` : p.antecipada ? "antecipada" : ""}
                      {p.taxa_esperada_pct && ` (esp. ${p.taxa_esperada_pct}%)`}
                    </small>
                    {p.revisao && (
                      <span className="status sit-amarelo" data-testid="cartoes-revisar" title={p.revisao}>
                        Revisar: alterada
                      </span>
                    )}
                    {p.divergente && (
                      <span className="status sit-vermelho" data-testid="cartoes-divergente">
                        Taxa diferente
                      </span>
                    )}
                  </td>
                  <td className="r num">{brl(p.valor_liquido)}</td>
                  <td className="num">
                    {p.pago_em ? dataBRd(p.pago_em) : dataBRd(p.previsao)}
                    <small className="muted" style={{ display: "block" }}>
                      {p.pago_em ? "paga" : "prevista"}
                      {p.antecipada && " · antecipada"}
                    </small>
                  </td>
                  <td>
                    <span className={`status ${s.cor}`}>{s.rotulo}</span>
                    {p.conciliada && <small className="muted" style={{ display: "block" }}>baixada pelo repasse</small>}
                    {p.venda_situacao === "cancelada_parcial" && <small className="muted" style={{ display: "block" }}>cancelamento parcial</small>}
                  </td>
                  <td>
                    {p.lancamento_id ? (
                      <div className="cell-name">
                        <Link to="/financeiro/contas-a-receber/$id" params={{ id: p.lancamento_id }}>
                          <b>Conta {p.lancamento_numero}</b>
                        </Link>
                        <small>{COMO[p.casamento] ? `casada ${COMO[p.casamento]}` : ""}</small>
                        {podeAcao && p.revisao && (
                          <button className="link" onClick={() => revisar(p)} data-testid="cartoes-revisada">
                            Marcar como revisada
                          </button>
                        )}
                        {podeAcao && !p.conciliada && (
                          <button className="link" onClick={() => soltar(p)}>
                            Desvincular
                          </button>
                        )}
                      </div>
                    ) : p.situacao === "cancelada" ? (
                      <span className="muted">—</span>
                    ) : podeAcao ? (
                      <button className="btn" style={{ height: 28 }} onClick={() => onVincular(p)} data-testid="cartoes-vincular">
                        <LinkIcon className="ic" /> Vincular
                      </button>
                    ) : (
                      <span className="muted">Sem conta</span>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </TabelaResponsiva>
      <Rodape total={dados?.total ?? 0} page={page} setPage={setPage} porPagina={porPagina} />
    </>
  );
}

function TabelaRepasses({ dados, carregando, page, setPage, porPagina, podeAcao, onConciliar }: { dados?: Schemas["PaginaRepassesAdquirente"]; carregando: boolean; page: number; setPage: (n: number) => void; porPagina: number; podeAcao: boolean; onConciliar: (r: Repasse) => void }) {
  const { nome: ADQ_NOME } = useAdq();
  if (carregando) return <Spinner />;
  const itens = dados?.items ?? [];
  if (itens.length === 0) return <Empty icon={<CreditCard className="ic" />} title="Nenhum repasse registrado" text={`Os repasses constam no arquivo de conciliação do dia do pagamento da ${ADQ_NOME}.`} />;
  return (
    <>
      <TabelaResponsiva rotulo="Repasses"
        className="table-wrap reveal"
        colunas={[
          { id: "data", label: "Data", prioridade: 1 },
          { id: "carteira", label: "Arranjo", prioridade: 2 },
          { id: "valor", label: "Valor", prioridade: 1 },
          { id: "parcelas", label: "Parcelas", prioridade: 3 },
          { id: "taxa", label: "Taxa", prioridade: 2 },
          { id: "situacao", label: "Situação", prioridade: 1 },
          { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
        ]}
      >
        <table data-testid="cartoes-repasses">
          <thead>
            <tr>
              <th>Data</th>
              <th>Arranjo</th>
              <th className="r">Valor</th>
              <th className="r">Parcelas</th>
              <th className="r">Taxa</th>
              <th>Situação</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {itens.map((x, k) => (
              <tr key={x.id} style={{ ["--i" as string]: k }} data-testid="cartoes-linha-repasse">
                <td className="num">{dataBRd(x.data)}</td>
                <td>{x.carteira || "—"}</td>
                <td className="r num">{brl(x.valor)}</td>
                <td className="r num">{x.parcelas || "—"}</td>
                <td className="r num">{x.parcelas ? brl(x.taxa) : "—"}</td>
                <td>
                  {x.conciliado ? (
                    <div className="cell-name">
                      <span className="status sit-verde">Conciliado</span>
                      {x.extrato_id && (
                        <Link to="/financeiro/conciliacao/$id" params={{ id: x.extrato_id }}>
                          <small>Ver o extrato</small>
                        </Link>
                      )}
                    </div>
                  ) : x.pronto ? (
                    <div className="cell-name">
                      <span className="status sit-amarelo">Pronto para conciliar</span>
                      <small>{x.linhas_candidatas ? `${x.linhas_candidatas} ${plural(x.linhas_candidatas, "linha", "linhas")} no extrato` : "importe o extrato do banco"}</small>
                    </div>
                  ) : (
                    <div className="cell-name">
                      <span className="status sit-vermelho">Com pendência</span>
                      <small data-testid="cartoes-bloqueio">{x.bloqueio}</small>
                    </div>
                  )}
                </td>
                <td>
                  <div className="row-act show">
                    {!x.conciliado && podeAcao && (
                      <button className="btn primary" style={{ height: 28 }} disabled={!x.pronto || x.linhas_candidatas === 0} onClick={() => onConciliar(x)} data-testid="cartoes-conciliar">
                        Conciliar
                      </button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </TabelaResponsiva>
      <Rodape total={dados?.total ?? 0} page={page} setPage={setPage} porPagina={porPagina} />
    </>
  );
}

function ImportarModal({ onClose, onFeito }: { onClose: () => void; onFeito: () => Promise<unknown> }) {
  const adq = useAdq();
  const ADQ_NOME = adq.nome;
  const toast = useToast();
  const [arquivo, setArquivo] = useState<File | null>(null);
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [resultado, setResultado] = useState<Schemas["ImportacaoAdquirente"] | null>(null);
  const enviar = async () => {
    if (!arquivo) return;
    setEnviando(true);
    setErro("");
    try {
      const x = await enviarArquivo(adq.id, arquivo);
      setResultado(x);
      toast(x.mensagem);
      await onFeito();
    } catch (e) {
      setErro(msgErroCampo(e, ["arquivo"], "Não foi possível importar o arquivo."));
    } finally {
      setEnviando(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={`Importar arquivo da ${ADQ_NOME}`}
      footer={
        resultado ? (
          <button className="btn primary" onClick={onClose}>
            Fechar
          </button>
        ) : (
          <>
            <button className="btn ghost" onClick={onClose}>
              Cancelar
            </button>
            <Button className="primary" onClick={enviar} carregando={enviando} disabled={!arquivo} data-testid="cartoes-enviar">
              Importar
            </Button>
          </>
        )
      }
    >
      {resultado ? (
        <div data-testid="cartoes-resultado">
          <p style={{ marginTop: 0 }}>
            <b>{resultado.mensagem}</b>
          </p>
          <dl className="conc-previa">
            <div>
              <dt>Vendas no arquivo</dt>
              <dd className="num">{resultado.transacoes}</dd>
            </div>
            <div>
              <dt>Parcelas</dt>
              <dd className="num">{resultado.parcelas}</dd>
            </div>
            <div>
              <dt>Conciliadas com conta a receber</dt>
              <dd className="num">{resultado.casadas_contas}</dd>
            </div>
            <div>
              <dt>Ainda sem conta a receber</dt>
              <dd className="num">{resultado.sem_conta}</dd>
            </div>
            <div>
              <dt>Taxa diferente da esperada</dt>
              <dd className="num">{resultado.divergentes}</dd>
            </div>
            <div>
              <dt>Repasses com linha no extrato</dt>
              <dd className="num">{resultado.pagamentos_com_linha}</dd>
            </div>
          </dl>
        </div>
      ) : (
        <>
          <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>
            Arquivo de conciliação da {ADQ_NOME} ({adq.formato}): {adq.origem}. Reimportar o mesmo arquivo não duplica nada.
          </p>
          <Field label="Arquivo" req>
            <input type="file" accept={adq.aceita || undefined} onChange={(e) => setArquivo(e.target.files?.[0] ?? null)} data-testid="cartoes-arquivo" />
          </Field>
          {erro && (
            <div className="note warn" role="alert" data-testid="cartoes-erro">
              <Warning className="ic" />
              <div>{erro}</div>
            </div>
          )}
        </>
      )}
    </Modal>
  );
}

function ConfigModal({ inicial, onClose, onFeito }: { inicial: Schemas["ConfigAdquirente"]; onClose: () => void; onFeito: () => Promise<unknown> }) {
  const adq = useAdq();
  const ADQ = adq.id;
  const ADQ_NOME = adq.nome;
  const toast = useToast();
  const contas = useFinContas();
  const plano = useFinPlano();
  const [codigo, setCodigo] = useState(inicial.codigo_afiliacao);
  const [conta, setConta] = useState(inicial.conta_bancaria_id ?? "");
  const [planoTaxa, setPlanoTaxa] = useState(inicial.plano_taxa_id ?? "");
  const [dias, setDias] = useState(String(inicial.tolerancia_dias));
  const [tolValor, setTolValor] = useState(inicial.tolerancia_valor);
  const [mdrC, setMdrC] = useState(inicial.mdr_credito);
  const [mdrD, setMdrD] = useState(inicial.mdr_debito);
  const [tolTaxa, setTolTaxa] = useState(inicial.tolerancia_taxa);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const [salvando, setSalvando] = useState(false);
  const despesas = (plano.data ?? []).filter((p) => p.nivel === 3 && p.movimentacao === "pagamento" && p.ativo);
  const salvar = async () => {
    setSalvando(true);
    setErros({});
    try {
      await api.call(
        api.client.PUT("/financeiro/cartoes/adquirentes/{adquirente}/config", {
          params: { path: { adquirente: ADQ } },
          body: {
            codigo_afiliacao: codigo,
            conta_bancaria_id: conta || "00000000-0000-0000-0000-000000000000",
            plano_taxa_id: planoTaxa || "00000000-0000-0000-0000-000000000000",
            tolerancia_dias: Number(dias) || 0,
            tolerancia_valor: tolValor,
            mdr_credito: mdrC,
            mdr_debito: mdrD,
            tolerancia_taxa: tolTaxa,
          },
        }),
      );
      toast("Configuração salva. As taxas esperadas já valem para as parcelas importadas.");
      await onFeito();
      onClose();
    } catch (e) {
      if (e instanceof ApiError && temErrosDeCampo(e)) {
        setErros(e.fields);
        irParaErro();
      }
      else toast(msgErro(e), "erro");
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={`Configurar a conciliação da ${ADQ_NOME}`}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <Button className="primary" onClick={salvar} carregando={salvando} data-testid="cartoes-config-salvar">
            Salvar
          </Button>
        </>
      }
    >
      <ErroApoio consultas={[[contas, OQUE.contas], [plano, OQUE.plano]]} />
      <div className="fgrid g2">
        <Field label={`${capitalizar(inicial.rotulo_codigo)} desta loja`} error={erros.codigo_afiliacao} hint={`Vincula a loja aos arquivos e à conexão da ${ADQ_NOME}. Cada código se aplica a uma loja.`}>
          <Input value={codigo} onChange={(e) => setCodigo(digits(e.target.value))} inputMode="numeric" data-testid="cartoes-cfg-codigo" />
        </Field>
        <Field label={`Conta bancária onde a ${ADQ_NOME} deposita`} error={erros.conta_bancaria_id} hint="As linhas do extrato desta conta são conciliadas com os repasses.">
          <Select value={conta} onChange={(e) => setConta(e.target.value)} placeholder="Nenhuma" options={(contas.data?.items ?? []).filter((x) => x.ativo).map((x) => ({ value: x.id, label: x.nome }))} data-testid="cartoes-cfg-conta" />
        </Field>
        <Field label="Conta do plano para a taxa" error={erros.plano_taxa_id} hint="A taxa da adquirente é lançada como despesa nesta conta, na baixa. Vazio = tarifas da DRE.">
          <SelectBusca value={planoTaxa} onChange={(e) => setPlanoTaxa(e.target.value)} placeholder="Tarifas (padrão da DRE)" options={despesas.map((p) => ({ value: p.id, label: `${p.codigo} ${p.nome}` }))} data-testid="cartoes-cfg-plano" />
        </Field>
        <Field label="Taxa esperada no crédito (%)" error={erros.mdr_credito} hint="Quando a forma de pagamento não tem taxa própria. 0 = não conferir.">
          <Input kind="decimal" value={mdrC} onChange={(e) => setMdrC(e.target.value)} data-testid="cartoes-cfg-mdr-credito" />
        </Field>
        <Field label="Taxa esperada no débito (%)" error={erros.mdr_debito}>
          <Input kind="decimal" value={mdrD} onChange={(e) => setMdrD(e.target.value)} data-testid="cartoes-cfg-mdr-debito" />
        </Field>
        <Field label="Tolerância da taxa (pontos %)" error={erros.tolerancia_taxa} hint="Diferença aceita antes de marcar como divergente.">
          <Input kind="decimal" value={tolTaxa} onChange={(e) => setTolTaxa(e.target.value)} />
        </Field>
        <Field label="Tolerância de valor (R$)" error={erros.tolerancia_valor} hint="Na conciliação da parcela com a conta a receber e do repasse com o extrato.">
          <Input kind="moeda" value={tolValor} onChange={(e) => setTolValor(e.target.value)} />
        </Field>
        <Field label="Tolerância de dias" error={erros.tolerancia_dias} hint="Entre a data prevista e o vencimento da conta, e entre o repasse e o extrato.">
          <Input kind="inteiro" value={dias} onChange={(e) => setDias(e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}

function VincularModal({ parcela, onClose, onFeito }: { parcela: Parcela; onClose: () => void; onFeito: () => Promise<unknown> }) {
  const toast = useToast();
  const [q, setQ] = useState("");
  const cand = useQuery({
    queryKey: ["cartoes-candidatos", parcela.id, q],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/parcelas/{id}/candidatos", { params: { path: { id: parcela.id }, query: { q } } })),
    placeholderData: keepPreviousData,
  });
  const vincular = async (id: string) => {
    try {
      await api.call(api.client.POST("/financeiro/cartoes/parcelas/{id}/vincular", { params: { path: { id: parcela.id } }, body: { lancamento_id: id } }));
      toast("Parcela vinculada à conta a receber.");
      await onFeito();
      onClose();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  return (
    <Modal open onClose={onClose} title={`Vincular a venda ${parcela.nsu} (${parcela.numero}/${parcela.num_parcelas})`} footer={<button className="btn ghost" onClick={onClose}>Fechar</button>}>
      <p style={{ margin: "0 0 10px", color: "var(--text-2)" }}>
        Parcela de {brl(parcela.valor_bruto)} · {parcela.pago_em ? `paga em ${dataBRd(parcela.pago_em)}` : `prevista para ${dataBRd(parcela.previsao)}`}. Contas a receber de cartão em aberto, da mais próxima à mais distante:
      </p>
      <Field label="Buscar">
        <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Descrição ou nº da conta" />
      </Field>
      <AvisoAtualizar q={cand} />
      <CorpoDaLista
        q={cand}
        oque="as contas a receber"
        vazio={!cand.data?.length ? <Empty title="Nenhuma conta a receber de cartão em aberto" text="Cadastre a venda no cartão em Contas a receber e volte aqui." /> : null}
      >
        <ul className="lista-simples" data-testid="cartoes-candidatos">
          {(cand.data ?? []).map((x) => (
            <li key={x.lancamento_id} style={{ display: "flex", gap: 10, alignItems: "center", justifyContent: "space-between", padding: "8px 0", borderBottom: "1px solid var(--border)" }}>
              <div className="cell-name">
                <b>
                  Conta {x.numero} · {x.descricao}
                </b>
                <small>
                  {x.forma} · parcela {x.parcela}/{x.parcelas} · vence {dataBRd(x.vencimento)} · saldo {brl(x.saldo)}
                </small>
              </div>
              <button className="btn" onClick={() => vincular(x.lancamento_id)} data-testid="cartoes-escolher-conta">
                Vincular
              </button>
            </li>
          ))}
        </ul>
      </CorpoDaLista>
    </Modal>
  );
}

function ConciliarModal({ repasse, onClose, onFeito }: { repasse: Repasse; onClose: () => void; onFeito: () => Promise<unknown> }) {
  const toast = useToast();
  const [enviando, setEnviando] = useState("");
  const { confirm, node: avisoMaquininha } = useConfirm();
  const linhas = useQuery({
    queryKey: ["cartoes-linhas", repasse.id],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/repasses/{id}/linhas", { params: { path: { id: repasse.id } } })),
  });
  const conciliar = async (linha: string) => {
    setEnviando(linha);
    try {
      const feito = await naMaquininha(confirm, (confirmar) =>
        api.call(api.client.POST("/financeiro/cartoes/repasses/{id}/conciliar", { params: { path: { id: repasse.id } }, body: { linha_id: linha, confirmar_cobranca_na_maquininha: confirmar || undefined } })),
      );
      if (!feito) return;
      toast("Repasse conciliado: as contas a receber foram baixadas e a taxa lançada como despesa.");
      await onFeito();
      onClose();
    } catch (e) {
      toast(msgErro(e), "erro");
    } finally {
      setEnviando("");
    }
  };
  return (
    <>
      {avisoMaquininha}
    <Modal open onClose={onClose} title={`Conciliar o repasse de ${dataBRd(repasse.data)}`} footer={<button className="btn ghost" onClick={onClose}>Fechar</button>}>
      <p style={{ margin: "0 0 10px", color: "var(--text-2)" }}>
        Repasse de {brl(repasse.valor)} ({repasse.parcelas} {plural(repasse.parcelas, "parcela", "parcelas")}, taxa de {brl(repasse.taxa)}). Selecione a linha do extrato que recebeu o depósito. Cada conta a receber é baixada pelo valor bruto, com a taxa como despesa; o banco recebe o valor líquido.
      </p>
      <CorpoDaLista
        q={linhas}
        oque="as linhas do extrato"
        vazio={!linhas.data?.length ? <Empty title="Nenhuma linha no extrato" text="Importe o extrato do banco em Conciliação bancária." /> : null}
      >
        <ul className="lista-simples" data-testid="cartoes-linhas-extrato">
          {(linhas.data ?? []).map((l) => (
            <li key={l.linha_id} style={{ display: "flex", gap: 10, alignItems: "center", justifyContent: "space-between", padding: "8px 0", borderBottom: "1px solid var(--border)" }}>
              <div className="cell-name">
                <b className="num">{brl(l.valor)}</b>
                <small>
                  {dataBRd(l.data)} · {l.descricao}
                </small>
              </div>
              <Button className="primary" onClick={() => conciliar(l.linha_id)} carregando={enviando === l.linha_id} data-testid="cartoes-escolher-linha">
                Conciliar
              </Button>
            </li>
          ))}
        </ul>
      </CorpoDaLista>
    </Modal>
    </>
  );
}
