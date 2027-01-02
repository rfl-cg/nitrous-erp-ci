import { FUSO_BRASILIA } from "../../lib/datas";
import { dataHoraBR } from "../../lib/format";
import { msgErroSimples } from "../../lib/erro";
import { CalendarCheck, PaperPlaneTilt, PauseCircle, PencilSimple, PlayCircle, Trash } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import { useModoUI } from "../../shell/modo-ui";
import { api } from "../../lib/session";
import { plural } from "../../lib/format";
import { Empty, Modal, Spinner, useConfirm, useToast } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar } from "../../ui/ErroCarregar";
import { AgendarEnvio, chaveAgendados, FORMATOS, resumoFrequencia, type Agendamento, type OrigemEnvio } from "./AgendarEnvio";
import "./relatorios.css";
import { semRede, SemRede } from "./SemRede";
import { kbArquivo } from "../../lib/numeros";

const CascaCelular = lazy(() => import("./celular/CascaCelular"));

const ESTADO: Record<string, { rotulo: string; classe: string }> = {
  ok: { rotulo: "Enviado", classe: "s-ok" },
  parcial: { rotulo: "Enviado em parte", classe: "s-vencer" },
  falha: { rotulo: "Falhou", classe: "s-cancel" },
  pausado: { rotulo: "Pausado", classe: "s-draft" },
  perdido: { rotulo: "Pulado", classe: "s-draft" },
};

const quando = (iso?: string | null) => dataHoraBR(iso, { tz: FUSO_BRASILIA });

function origemDe(a: Agendamento): OrigemEnvio {
  if (a.origem === "personalizado") return { tipo: "personalizado", personalizadoId: a.personalizado_id ?? "" };
  if (a.origem === "painel") return { tipo: "painel", layoutId: a.layout_id ?? undefined };
  return { tipo: "relatorio", relatorioId: a.relatorio_id, filtros: a.filtros, colunas: a.colunas, sort: a.sort, ordem: a.ordem, temPeriodo: a.periodo !== "" || "de" in a.filtros };
}

const oQue = (a: Agendamento) => (a.origem === "painel" ? "Painel" : a.origem === "personalizado" ? "Relatório personalizado" : `Relatório ${a.relatorio_id}`);

const destinatariosDe = (a: Agendamento) => [...a.destinatarios.map((d) => d.nome), ...(a.enviar_contador ? ["o contador"] : [])];

function Historico({ agendamento, onFechar }: { agendamento: Agendamento | null; onFechar: () => void }) {
  const q = useQuery({
    queryKey: [...chaveAgendados, agendamento?.id, "execucoes"],
    queryFn: () => api.call(api.client.GET("/relatorios-agendados/{id}/execucoes", { params: { path: { id: agendamento!.id } } })),
    enabled: !!agendamento,
  });
  return (
    <Modal open={!!agendamento} onClose={onFechar} title={`Histórico: ${agendamento?.nome ?? ""}`} footer={<button className="btn" onClick={onFechar}>Fechar</button>}>
      <div className="rel-hist" data-testid="agendado-historico">
        <AvisoAtualizar q={q} />
        {semRede(q) ? <SemRede q={q} /> : <CorpoDaLista
          q={q}
          oque="o histórico de envios"
          vazio={(q.data?.items.length ?? 0) === 0 ? <Empty title="Nenhum envio ainda" text="No horário agendado, cada envio aparece aqui, com o motivo em caso de falha." /> : null}
        >
          {(q.data?.items ?? []).map((x) => (
            <div key={x.id} className="rel-hist-item" data-testid="agendado-execucao" data-status={x.status}>
              <div>
                <span className={`status ${ESTADO[x.status]?.classe ?? "s-draft"}`}>{ESTADO[x.status]?.rotulo ?? x.status}</span>
                {x.manual && <small> · enviado agora, a seu pedido</small>}
              </div>
              <small>{quando(x.iniciado_em)}</small>
              {x.arquivo && (
                <small>
                  {x.arquivo} · {kbArquivo(x.bytes)} · {x.enviados} de {x.destinatarios} {x.destinatarios === 1 ? "destinatário" : "destinatários"}
                </small>
              )}
              {x.erro && <p className="rel-hist-erro">{x.erro}</p>}
            </div>
          ))}
        </CorpoDaLista>}
      </div>
    </Modal>
  );
}

export function Agendados() {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const lista = useQuery({ queryKey: chaveAgendados, queryFn: () => api.call(api.client.GET("/relatorios-agendados")) });
  const [editando, setEditando] = useState<Agendamento | null>(null);
  const [historico, setHistorico] = useState<Agendamento | null>(null);
  const aviso = (e: unknown, padrao: string) => toast(msgErroSimples(e, padrao), "erro");
  const refazer = () => qc.invalidateQueries({ queryKey: chaveAgendados });
  const pausar = useMutation({
    mutationFn: (a: Agendamento) => api.call(api.client.POST(a.ativo ? "/relatorios-agendados/{id}/pausar" : "/relatorios-agendados/{id}/retomar", { params: { path: { id: a.id } } })),
    onSuccess: (_, a) => (toast(a.ativo ? "Envio pausado" : "Envio retomado"), refazer()),
    onError: (e) => aviso(e, "Não foi possível alterar o agendamento."),
  });
  const enviarAgora = useMutation({
    mutationFn: (a: Agendamento) => api.call(api.client.POST("/relatorios-agendados/{id}/enviar-agora", { params: { path: { id: a.id } } })),
    onSuccess: (x) => (x.status === "ok" ? toast("Enviado") : toast(x.erro || "O envio não foi concluído. Veja o histórico.", "erro"), refazer()),
    onError: (e) => aviso(e, "Não foi possível enviar."),
  });
  const excluir = useMutation({
    mutationFn: (a: Agendamento) => api.call(api.client.DELETE("/relatorios-agendados/{id}", { params: { path: { id: a.id } } })),
    onSuccess: () => (toast("Agendamento excluído"), refazer()),
    onError: (e) => aviso(e, "Não foi possível excluir."),
  });
  const itens = lista.data?.items ?? [];
  const celular = useModoUI() === "celular";
  const nav = useNavigate();
  // no celular «Enviar agora» pergunta antes: o envio sai na hora e o botão fica sob o dedo
  const pedirEnvio = async (a: Agendamento) => {
    if (celular) {
      const para = destinatariosDe(a);
      const texto = `«${a.nome}» é enviado por e-mail neste momento para ${plural(para.length, "1 destinatário", `${para.length} destinatários`)}: ${para.join(", ")}.`;
      if (!(await confirm("Enviar relatório agora?", texto, "Enviar", false, "Cancelar", true))) return;
    }
    enviarAgora.mutate(a);
  };

  const conteudo = (
    <>
      <p className="rel-nota reveal" style={{ marginTop: 6 }}>
        Para agendar, abra um relatório (ou o Painel) e toque em «Agendar envio». Cada envio usa as suas permissões; se o acesso ao relatório for perdido, o envio é pausado e você é avisado.
      </p>
      <AvisoAtualizar q={lista} />
      {semRede(lista) ? <SemRede q={lista} /> : <CorpoDaLista
        q={lista}
        oque="os envios agendados"
        vazio={itens.length === 0 ? <Empty icon={<CalendarCheck className="ic" />} title="Nenhum envio agendado" text="Receba relatórios por e-mail, em PDF ou planilha, todo dia, toda semana ou todo mês." action={<Link to="/relatorios" className="btn">Selecionar um relatório</Link>} /> : null}
      >
        <div className="rel-agendados reveal" data-testid="agendados-lista">
          {itens.map((a) => (
            <article key={a.id} className={`rel-agendado ${a.ativo ? "" : "pausado"}`} data-testid="agendado" data-nome={a.nome}>
              <header>
                <b>{a.nome}</b>
                {a.ativo ? <span className="status s-ok">Ativo</span> : <span className="status s-draft">Pausado</span>}
                {a.ultimo_status && a.ultimo_status !== "pausado" && <span className={`status ${ESTADO[a.ultimo_status]?.classe ?? "s-draft"}`}>{ESTADO[a.ultimo_status]?.rotulo}</span>}
              </header>
              <p>
                {oQue(a)} · {FORMATOS[a.formato]} · {resumoFrequencia(a)}
              </p>
              <p className="rel-nota">
                Para {destinatariosDe(a).join(", ")}
              </p>
              <p className="rel-nota">
                {a.ativo ? `Próximo envio: ${quando(a.proxima_em)}` : a.pausado_motivo || "Pausado."}
                {a.ultima_em ? ` · Último: ${quando(a.ultima_em)}` : ""}
              </p>
              <div className="rel-agendado-acoes">
                <button className="btn" onClick={() => setHistorico(a)} data-testid="agendado-historico-abrir">
                  Histórico
                </button>
                <button className="btn" onClick={() => void pedirEnvio(a)} disabled={enviarAgora.isPending} data-testid="agendado-enviar-agora">
                  <PaperPlaneTilt className="ic" /> Enviar agora
                </button>
                <button className="btn" onClick={() => pausar.mutate(a)} disabled={pausar.isPending} data-testid="agendado-pausar">
                  {a.ativo ? <PauseCircle className="ic" /> : <PlayCircle className="ic" />} {a.ativo ? "Pausar" : "Retomar"}
                </button>
                <button className="btn" onClick={() => setEditando(a)} data-testid="agendado-editar">
                  <PencilSimple className="ic" /> Editar
                </button>
                <button
                  className="btn ghost"
                  onClick={async () => {
                    if (await confirm("Excluir este envio?", `«${a.nome}» deixa de ser enviado e o histórico é excluído.`, "Excluir", true, "Cancelar", celular)) excluir.mutate(a);
                  }}
                  aria-label={`Excluir ${a.nome}`}
                  data-testid="agendado-apagar"
                >
                  <Trash className="ic" />
                </button>
              </div>
            </article>
          ))}
        </div>
      </CorpoDaLista>}
    </>
  );

  return (
    <>
      {celular ? (
        <Suspense fallback={<Spinner />}>
          <CascaCelular nome="envios-agendados" titulo="Envios agendados" aoVoltar={() => void nav({ to: "/relatorios" })}>
            {conteudo}
          </CascaCelular>
        </Suspense>
      ) : (
    <div className="rel-raiz">
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/relatorios">Relatórios</Link>
          </div>
          <h1>Envios agendados</h1>
        </div>
      </div>
          {conteudo}
        </div>
      )}
      {editando && <AgendarEnvio aberto onFechar={() => setEditando(null)} origem={origemDe(editando)} nomeSugerido={editando.nome} existente={editando} />}
      <Historico agendamento={historico} onFechar={() => setHistorico(null)} />
      {node}
    </>
  );
}
