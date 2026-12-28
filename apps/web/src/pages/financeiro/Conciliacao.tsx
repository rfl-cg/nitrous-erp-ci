import { msgErroCampo } from "../../lib/erro";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import type { Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, CreditCard, Eye, Funnel, Link as LinkIcon, UploadSimple, Warning } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { brl, plural } from "../../lib/format";
import { api } from "../../lib/session";
import { Empty, Field, Input, Modal, Motivo, Select, Spinner, useToast, ThAcoes } from "../../ui/ui";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../ui/ErroCarregar";
import { LinkLinha } from "../../ui/LinkLinha";
import { dataBRd, FinTabs, OQUE, useFinContas } from "./comum";
import { BotoesPagina } from "../../ui/Paginacao";

const OPEN_FINANCE_MOTIVO = "Integração automática com o banco: aguarda decisão de fornecedor e custo";

export type Extrato = Schemas["ExtratoBancario"];
export type PreviaExtrato = Schemas["ExtratoPrevia"];

/** Envia o arquivo OFX com a conta escolhida (multipart), para a prévia ou para a importação. */
async function enviarExtrato<T>(path: string, conta: string, arquivo: File): Promise<T> {
  return api.upload<T>(path, arquivo, arquivo.name, "POST", { campos: { conta_id: conta } });
}

export function ImportarExtratoModal({ onClose }: { onClose: () => void }) {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const contas = useFinContas();
  const opcoes = (contas.data?.items ?? []).filter((c) => c.ativo && c.integracao !== "open_finance");
  const [conta, setConta] = useState("");
  const [arquivo, setArquivo] = useState<File | null>(null);
  const [previa, setPrevia] = useState<PreviaExtrato | null>(null);
  const [erro, setErro] = useState("");
  const [lendo, setLendo] = useState(false);
  const [enviando, setEnviando] = useState(false);
  const contaId = conta || opcoes.find((c) => c.integracao === "ofx")?.id || opcoes[0]?.id || "";

  useEffect(() => {
    setPrevia(null);
    setErro("");
    if (!arquivo || !contaId) return;
    let vivo = true;
    setLendo(true);
    enviarExtrato<PreviaExtrato>("/financeiro/extratos/previa", contaId, arquivo)
      .then((p) => vivo && setPrevia(p))
      .catch((e) => vivo && setErro(msgErroCampo(e, ["arquivo", "conta_id"], "Não foi possível ler o arquivo.")))
      .finally(() => vivo && setLendo(false));
    return () => {
      vivo = false;
    };
  }, [arquivo, contaId]);

  const importar = async () => {
    if (!arquivo || !contaId) return;
    setEnviando(true);
    try {
      const r = await enviarExtrato<Schemas["ExtratoImportado"]>("/financeiro/extratos", contaId, arquivo);
      qc.invalidateQueries({ queryKey: ["fin-extratos"] });
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
      onClose();
      if (r.extrato_id) {
        toast(`${r.novas} ${plural(r.novas, "linha importada", "linhas importadas")}${r.ja_importadas ? ` · ${r.ja_importadas} ${plural(r.ja_importadas, "já estava importada", "já estavam importadas")}` : ""}`);
        nav({ to: "/financeiro/conciliacao/$id", params: { id: r.extrato_id } });
      } else {
        toast("Todas as linhas deste arquivo já haviam sido importadas.");
      }
    } catch (e) {
      setErro(msgErroCampo(e, ["arquivo"], "Não foi possível concluir."));
    } finally {
      setEnviando(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      title="Importar extrato bancário"
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={importar} disabled={enviando || lendo || !previa || previa.novas === 0} data-testid="extrato-importar">
            {previa && previa.novas > 0 ? `Importar ${previa.novas} ${plural(previa.novas, "linha", "linhas")}` : "Importar"}
          </button>
        </>
      }
    >
      <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>O arquivo é lido aqui e nada é salvo até a confirmação. Formato aceito: .OFX (baixe no internet banking do seu banco).</p>
      <ErroApoio consultas={[[contas, OQUE.contas]]} />
      <div className="fgrid g2">
        <Field label="Conta bancária" req>
          <Select value={contaId} onChange={(e) => setConta(e.target.value)} options={opcoes.map((c) => ({ value: c.id, label: c.nome }))} data-testid="extrato-conta" />
        </Field>
        <Field label="Arquivo .OFX" req>
          <input type="file" accept=".ofx,.OFX,application/x-ofx,text/plain" onChange={(e) => setArquivo(e.target.files?.[0] ?? null)} data-testid="extrato-arquivo" />
        </Field>
      </div>
      {lendo && (
        <p style={{ display: "flex", gap: 8, alignItems: "center", color: "var(--text-2)" }}>
          <Spinner /> Lendo o arquivo…
        </p>
      )}
      {erro && (
        <div className="note warn" role="alert" data-testid="extrato-erro">
          <Warning className="ic" />
          <div>{erro}</div>
        </div>
      )}
      {previa && (
        <div className="conc-previa" data-testid="extrato-previa">
          <dl>
            <div>
              <dt>Período</dt>
              <dd className="num">
                {dataBRd(previa.periodo_inicio)} a {dataBRd(previa.periodo_fim)}
              </dd>
            </div>
            <div>
              <dt>Linhas no arquivo</dt>
              <dd className="num">{previa.linhas}</dd>
            </div>
            <div>
              <dt>Novas</dt>
              <dd className="num">
                <b>{previa.novas}</b>
              </dd>
            </div>
            <div>
              <dt>Já importadas</dt>
              <dd className="num">{previa.ja_importadas}</dd>
            </div>
            <div>
              <dt>Entradas novas</dt>
              <dd className="num v-in">{brl(previa.creditos)}</dd>
            </div>
            <div>
              <dt>Saídas novas</dt>
              <dd className="num v-out">{brl(previa.debitos)}</dd>
            </div>
            {previa.saldo_final !== "" && (
              <div>
                <dt>Saldo final do banco</dt>
                <dd className="num">
                  {brl(previa.saldo_final)}
                  {previa.saldo_data && <small className="muted"> em {dataBRd(previa.saldo_data)}</small>}
                </dd>
              </div>
            )}
            {previa.banco && (
              <div>
                <dt>Instituição</dt>
                <dd>{previa.banco}</dd>
              </div>
            )}
          </dl>
          {previa.avisos.map((a) => (
            <div className="note warn" key={a}>
              <Warning className="ic" />
              <div>{a}</div>
            </div>
          ))}
          {previa.novas === 0 && <p className="muted">Todas as linhas deste arquivo já estão importadas nesta conta. Nada será duplicado.</p>}
        </div>
      )}
    </Modal>
  );
}

const SITUACAO = [
  { value: "", label: "Todas" },
  { value: "andamento", label: "Em andamento" },
  { value: "concluida", label: "Concluída" },
];

export function ConciliacaoLista() {
  const registrosPorPagina = useRegistrosPorPagina();
  const nav = useNavigate();
  const contas = useFinContas();
  const [importar, setImportar] = useState(() => new URLSearchParams(location.search).get("importar") === "1");
  const [conta, setConta] = useState("");
  const [situacao, setSituacao] = useState("");
  const [de, setDe] = useState("");
  const [ate, setAte] = useState("");
  const [busca, setBusca] = useState(false);
  const [page, setPage] = useState(1);
  const filtro = { conta_id: conta || undefined, situacao: (situacao || undefined) as "andamento" | "concluida" | undefined, de: de || undefined, ate: ate || undefined, loja_id: undefined, page, per_page: registrosPorPagina };
  const lista = useQuery({
    queryKey: ["fin-extratos", filtro, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/financeiro/extratos", { params: { query: filtro } })),
    placeholderData: keepPreviousData,
  });
  const itens = lista.data?.items ?? [];
  const filtrado = !!(conta || situacao || de || ate);

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Conciliação bancária</h1>
        </div>
        <div className="actions">
          <Link to="/financeiro/conciliacao/cartoes" className="btn" data-testid="ir-cartoes">
            <CreditCard className="ic" />
            Conciliação de cartões
          </Link>
          <button className="btn" disabled title={OPEN_FINANCE_MOTIVO} aria-describedby="open-finance-motivo" data-testid="open-finance">
            <LinkIcon className="ic" />
            Configurar Open Finance
          </button>
          <Motivo id="open-finance-motivo">{OPEN_FINANCE_MOTIVO}</Motivo>
          <button className="btn ghost" onClick={() => setBusca(!busca)} aria-expanded={busca} aria-label="Busca avançada">
            <Funnel className="ic" />
          </button>
          <button className="btn primary" onClick={() => setImportar(true)} data-testid="importar-extrato">
            <UploadSimple className="ic" />
            Importar extrato bancário
          </button>
        </div>
      </div>
      <FinTabs />
      <div className="fin-banner reveal">
        <ArrowsClockwise className="ic" />
        <div>
          <b>Cada extrato importado vira uma conciliação:</b> o sistema concilia os lançamentos do banco com as contas a pagar e a receber, pelas regras de cada conta bancária.
        </div>
      </div>
      {busca && (
        <section className="fin-busca reveal">
          <ErroApoio consultas={[[contas, OQUE.contas]]} />
          <div className="fgrid g4">
            <Field label="Conta bancária">
              <Select value={conta} onChange={(e) => (setConta(e.target.value), setPage(1))} placeholder="Todas as contas" options={(contas.data?.items ?? []).map((c) => ({ value: c.id, label: c.nome }))} />
            </Field>
            <Field label="Situação">
              <Select value={situacao} onChange={(e) => (setSituacao(e.target.value), setPage(1))} options={SITUACAO} />
            </Field>
            <Field label="Período de">
              <Input type="date" value={de} onChange={(e) => (setDe(e.target.value), setPage(1))} />
            </Field>
            <Field label="até">
              <Input type="date" value={ate} onChange={(e) => (setAte(e.target.value), setPage(1))} />
            </Field>
          </div>
          <div className="acts">
            <button className="btn ghost" onClick={() => (setConta(""), setSituacao(""), setDe(""), setAte(""), setPage(1))}>
              Limpar
            </button>
          </div>
        </section>
      )}
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as conciliações"
        vazio={itens.length === 0 ? (
          <Empty
            icon={<ArrowsClockwise className="ic" />}
            title={filtrado ? "Nenhuma conciliação com esse filtro" : "Nenhuma conciliação registrada"}
            text={filtrado ? "Limpe a busca para ver todos os extratos." : "Importe um extrato .OFX para o sistema conciliar os lançamentos do banco com o seu financeiro."}
            action={
              !filtrado && (
                <button className="btn primary" onClick={() => setImportar(true)}>
                  <UploadSimple className="ic" />
                  Importar extrato bancário
                </button>
              )
            }
          />
        ) : null}
      >
        <>
          <TabelaResponsiva rotulo="Conciliação bancária" className="table-wrap reveal" colunas={[{ id: "conta", label: "Conta bancária", prioridade: 1 }, { id: "extrato", label: "Extrato", prioridade: 1 }, { id: "linhas", label: "Linhas", prioridade: 2 }, { id: "resolvidas", label: "Resolvidas", prioridade: 2 }, { id: "situacao", label: "Situação", prioridade: 1 }, { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" }]}>
            <table>
              <thead>
                <tr>
                  <th>Conta bancária</th>
                  <th>Extrato</th>
                  <th className="r">Linhas</th>
                  <th className="r">Resolvidas</th>
                  <th>Situação</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((x, k) => (
                  <tr key={x.id} style={{ ["--i" as string]: k }} {...linhaClicavel(() => nav({ to: "/financeiro/conciliacao/$id", params: { id: x.id } }), { href: `/financeiro/conciliacao/${x.id}` })} data-testid="linha-extrato">
                    <td>
                      <div className="cell-name">
                        <b><LinkLinha href={`/financeiro/conciliacao/${x.id}`}>{x.conta_nome}</LinkLinha></b>
                        <small>{x.arquivo_nome}</small>
                      </div>
                    </td>
                    <td className="num">
                      {dataBRd(x.periodo_inicio)} a {dataBRd(x.periodo_fim)}
                    </td>
                    <td className="r num">{x.linhas}</td>
                    <td className="r num">
                      {x.conciliadas + x.ignoradas} <span className="muted">de {x.linhas}</span>
                    </td>
                    <td>
                      <span className={`status ${x.situacao === "concluida" ? "sit-verde" : "sit-amarelo"}`}>{x.situacao === "concluida" ? "Concluída" : "Em andamento"}</span>
                    </td>
                    <td>
                      <div className="row-act show">
                        <button className="btn" style={{ height: 28 }} onClick={(e) => (e.stopPropagation(), nav({ to: "/financeiro/conciliacao/$id", params: { id: x.id } }))}>
                          {x.situacao === "concluida" ? (
                            <>
                              <Eye className="ic" /> Ver
                            </>
                          ) : (
                            "Conferir"
                          )}
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          <div className="tbl-foot">
            <span>Registros · {lista.data?.total ?? 0} no total</span>
            <div className="actions">
              <BotoesPagina pagina={page} total={lista.data?.total} tamanho={registrosPorPagina} paginar={setPage} botaoClasse="btn ghost" meio={<span>Página {page}</span>} />
            </div>
          </div>
        </>
      </CorpoDaLista>
      {importar && <ImportarExtratoModal onClose={() => setImportar(false)} />}
    </>
  );
}
