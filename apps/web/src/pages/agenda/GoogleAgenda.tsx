import { ArrowsClockwise, GoogleLogo, MicrosoftOutlookLogo } from "@phosphor-icons/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { fmtDataHoraCurta } from "../../lib/datas";
import { CHAVE_GOOGLE as CHAVE, useGoogleStatus, type GoogleStatus as Status } from "../../lib/google";
import { api } from "../../lib/session";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Button, Modal, Spinner, Switch, useConfirm, useToast } from "../../ui/ui";

// CON-08 / CRM-G14: «Google Agenda» e «Outlook». A agenda da pessoa aparece num calendário «Nitrous» da conta dela, e o que ela marca como
// ocupado lá volta para cá como bloco «Ocupado» (só o horário). A conexão é pessoal e passa pela Central de integrações (CON-09). O mesmo
// painel serve os dois provedores (mesmas rotas /google); a pessoa liga um por vez. Os data-testid do Google seguem `agenda-google-*`; os do
// Outlook, `agenda-outlook-*`.
type Provedor = "google" | "microsoft";
const PROV = {
  google: { chave: "google", conector: "google_agenda", titulo: "Google Agenda", nome: "Google", conta: "conta Google", Logo: GoogleLogo, ondeNome: "no Google",
    credenciais: "o aplicativo do Nitrous no Google ainda não foi configurado neste servidor" },
  microsoft: { chave: "outlook", conector: "outlook_agenda", titulo: "Outlook", nome: "Outlook", conta: "conta Outlook", Logo: MicrosoftOutlookLogo, ondeNome: "no Outlook",
    credenciais: "o aplicativo do Nitrous na Microsoft ainda não foi configurado neste servidor" },
} as const;


export function GoogleAgenda({ aberto, onFechar, provedor = "google" }: { aberto: boolean; onFechar: () => void; provedor?: Provedor }) {
  const P = PROV[provedor];
  const t = `agenda-${P.chave}`;
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [indo, setIndo] = useState(false);
  const q = useGoogleStatus(aberto);
  const s = q.data;
  const falha = (e: unknown) => toast(e instanceof Error && e.message ? e.message : "Não foi possível concluir. Tente novamente.");
  const atualizar = () => qc.invalidateQueries({ queryKey: CHAVE });
  // a agenda mostra a camada «Google» só para quem usa; mudar o que vai e volta muda a tela por trás
  const refazerAgenda = () => qc.invalidateQueries({ queryKey: ["agenda"] });

  const preferencias = useMutation({
    mutationFn: (p: { enviar_agenda: boolean; trazer_ocupado: boolean }) => api.call(api.client.PUT("/google/preferencias", { body: p })) as Promise<Status>,
    onSuccess: () => { atualizar(); refazerAgenda(); },
    onError: falha,
  });
  const sincronizar = useMutation({
    mutationFn: () => api.call(api.client.POST("/google/sincronizar")) as Promise<{ criados: number; atualizados: number; apagados: number; ocupados: number; pendentes: number }>,
    onSuccess: (r) => {
      atualizar(); refazerAgenda();
      toast(r.pendentes > 0 ? "Sincronizado parcialmente; o restante será processado na próxima execução." : `Sincronizado com o ${P.nome}.`);
    },
    onError: falha,
  });
  const desligar = useMutation({
    mutationFn: () => api.call(api.client.DELETE("/google")),
    onSuccess: () => { atualizar(); refazerAgenda(); toast(`${P.nome} desativado. O calendário «Nitrous» foi removido da sua conta.`); },
    onError: falha,
  });

  async function conectar() {
    setIndo(true);
    try {
      const r = await api.call(api.client.POST("/integracoes/provedores/{provedor}/conexoes/iniciar", { params: { path: { provedor: P.conector } }, body: {} }));
      if (r.tipo === "oauth" && r.url) window.location.assign(r.url);
    } catch (e) {
      falha(e);
    } finally {
      setIndo(false);
    }
  }
  async function pedirDesligar() {
    if (await confirm(`Desativar o ${P.nome}?`, `O calendário «Nitrous» será removido da sua ${P.conta} e os horários ocupados deixarão de ser importados. A agenda no sistema não é alterada.`, "Desativar", true)) desligar.mutate();
  }

  const falhou = estadoDaLista(q, false) === "erro";
  const ocupado = preferencias.isPending || sincronizar.isPending || desligar.isPending;

  return (
    <>
      <Modal open={aberto} onClose={onFechar} title={P.titulo}>
        <div className="ag-ical" data-testid={t}>
          <p style={{ margin: 0, color: "var(--text-2)" }}>
            Consulte a agenda do Nitrous em um calendário «Nitrous» {provedor === "google" ? "do Google" : "do Outlook"} e importe os horários marcados como ocupados. Dos compromissos {provedor === "google" ? "do Google" : "do Outlook"} é importado apenas o horário:
            nenhum título ou detalhe é copiado.
          </p>
          {q.isPending ? (
            <Spinner />
          ) : falhou || !s ? (
            <ErroCarregar q={q} oque={`a ligação com o ${P.nome}`} />
          ) : !s.conectado ? (
            (provedor === "google" ? s.disponivel : s.disponivel_microsoft) ? (
              <div className="ag-ical-acoes">
                <Button className="primary" carregando={indo} onClick={conectar} data-testid={`${t}-conectar`}><P.Logo className="ic" />Conectar minha {P.conta}</Button>
              </div>
            ) : (
              <p className="alert" role="status" style={{ margin: 0 }} data-testid={`${t}-aguardando`}>
                Aguardando credenciais: {P.credenciais}. Depois disso, basta conectar aqui.
              </p>
            )
          ) : s.provedor !== "" && s.provedor !== provedor ? (
            // a pessoa liga UM calendário por vez: o outro precisa ser desligado antes (nada é apagado sozinho)
            <p className="alert" role="status" style={{ margin: 0 }} data-testid={`${t}-outro`}>
              Você já ativou o {PROV[s.provedor].nome} ({s.conta}). Desative-o em «{PROV[s.provedor].titulo}» antes de ativar o {P.nome}.
            </p>
          ) : (
            <>
              <p style={{ margin: 0 }} data-testid={`${t}-conta`}>
                Conta: <b>{s.conta}</b>
              </p>
              {s.estado === "reconectar" && (
                <>
                  <p className="alert warn" role="alert" style={{ margin: 0 }} data-testid={`${t}-reconectar`}>
                    O {P.nome} recusou o acesso (a permissão foi retirada ou a senha foi alterada). Conecte novamente para retomar a sincronização.
                  </p>
                  <div className="ag-ical-acoes">
                    <Button className="primary" carregando={indo} onClick={conectar} data-testid={`${t}-reconectar-btn`}>Conectar novamente</Button>
                  </div>
                </>
              )}
              <div className="ag-sw">
                <span><b>Mostrar a minha agenda {P.ondeNome}</b><small>Cria o calendário «Nitrous» com os seus compromissos, tarefas e retornos.</small></span>
                <Switch checked={s.enviar_agenda} label={`Mostrar a minha agenda ${P.ondeNome}`} onChange={(v) => !ocupado && preferencias.mutate({ enviar_agenda: v, trazer_ocupado: s.trazer_ocupado })} />
              </div>
              <div className="ag-sw">
                <span><b>Importar horários ocupados {P.ondeNome}</b><small>Aparece como «Ocupado», só o horário, na sua agenda e na disponibilidade da equipe.</small></span>
                <Switch checked={s.trazer_ocupado} label={`Importar horários ocupados ${P.ondeNome}`} onChange={(v) => !ocupado && preferencias.mutate({ enviar_agenda: s.enviar_agenda, trazer_ocupado: v })} />
              </div>
              <p style={{ margin: 0, color: "var(--text-3)", fontSize: 13 }} data-testid={`${t}-resumo`}>
                {s.eventos} no calendário {provedor === "google" ? "do Google" : "do Outlook"} · {s.ocupados} horários ocupados · {s.ultima_sync_em ? `última sincronização em ${fmtDataHoraCurta(s.ultima_sync_em)}` : "ainda não sincronizou"}
              </p>
              {s.ultimo_erro && s.estado !== "reconectar" && <p className="alert warn" role="status" style={{ margin: 0 }} data-testid={`${t}-erro`}>{s.ultimo_erro}</p>}
              <div className="ag-ical-acoes">
                <Button className="primary" carregando={sincronizar.isPending} onClick={() => sincronizar.mutate()} disabled={s.estado !== "ativo"} data-testid={`${t}-sincronizar`}><ArrowsClockwise className="ic" />Sincronizar agora</Button>
                <button type="button" className="btn danger" onClick={pedirDesligar} disabled={ocupado} data-testid={`${t}-desligar`}>Desativar</button>
              </div>
            </>
          )}
        </div>
      </Modal>
      {node}
    </>
  );
}
