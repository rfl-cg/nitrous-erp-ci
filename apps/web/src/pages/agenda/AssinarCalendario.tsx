import { fmtDataHoraCurta } from "../../lib/datas";
import { Copy, DeviceMobile } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { copiarTexto } from "../../lib/copiar";
import { api } from "../../lib/session";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { useModoUI } from "../../shell/modo-ui";
import { Modal, Spinner, useConfirm, useToast } from "../../ui/ui";

// AGE-01: «Assinar no meu calendário». Gera um link secreto (.ics) que o Google Agenda, o Apple Calendário ou o Outlook assinam e
// atualizam sozinhos. O link só aparece uma vez, na criação: depois dela só dá para gerar outro (o anterior deixa de valer) ou revogar.

type Estado = { ativo: boolean; criado_em: string | null; ultimo_acesso_em: string | null };
type Link = { url: string; url_webcal: string; criado_em: string };

const quando = (iso: string) => fmtDataHoraCurta(iso);

export function AssinarCalendario({ aberto, onFechar }: { aberto: boolean; onFechar: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const modo = useModoUI();
  const { confirm, node } = useConfirm();
  const [link, setLink] = useState<Link | null>(null);
  const estado = useQuery({ queryKey: ["agenda-ical"], enabled: aberto, queryFn: () => api.call(api.client.GET("/agenda/ical")) as Promise<Estado> });
  const atualizar = () => qc.invalidateQueries({ queryKey: ["agenda-ical"] });
  const falha = (e: unknown) => toast(e instanceof Error && e.message ? e.message : "Não foi possível concluir. Tente novamente.");
  const gerar = useMutation({
    mutationFn: () => api.call(api.client.POST("/agenda/ical")) as Promise<Link>,
    onSuccess: (l) => { setLink(l); atualizar(); },
    onError: falha,
  });
  const revogar = useMutation({
    mutationFn: () => api.call(api.client.DELETE("/agenda/ical")),
    onSuccess: () => { setLink(null); atualizar(); toast("Link revogado. Os calendários podem exibir dados antigos por até 5 minutos."); },
    onError: falha,
  });
  const fechar = () => { setLink(null); onFechar(); };
  const novoLink = async () => {
    if (await confirm("Gerar um novo link?", "O link atual deixa de funcionar imediatamente. Os assinantes precisam assinar o novo link.", "Gerar novo link", true)) gerar.mutate();
  };
  const copiar = async () => {
    if (!link) return;
    toast((await copiarTexto(link.url)) ? "Link copiado." : "Não foi possível copiar; selecione o endereço e copie.");
  };
  const ativo = estado.data?.ativo ?? false;
  const criadoEm = estado.data?.criado_em;
  const ultimoAcesso = estado.data?.ultimo_acesso_em;
  // sem isto a falha parecia «ainda não tem um link» e «Gerar link» derrubava o link que já existe (TD-ERRO-LISTAS-e)
  const falhou = !link && estadoDaLista(estado, false) === "erro";

  return (
    <>
      <Modal open={aberto} onClose={fechar} title="Assinar no meu calendário">
        <div className="ag-ical" data-testid="agenda-ical">
          <p style={{ margin: 0, color: "var(--text-2)" }}>
            Consulte compromissos, tarefas, retornos e visitas no calendário do celular (Google, Apple ou Outlook). O calendário é atualizado automaticamente e o link é somente leitura: exibe os próximos 90 dias e os últimos 7, sem valores.
          </p>
          {estado.isPending ? (
            <Spinner />
          ) : falhou ? (
            <ErroCarregar q={estado} oque="o link do calendário" />
          ) : link ? (
            <>
              <label className="ag-ical-campo">
                <span>Seu link secreto</span>
                <input className="mono" readOnly value={link.url} onFocus={(e) => e.currentTarget.select()} data-testid="agenda-ical-url" />
              </label>
              <p className="alert warn" role="status" style={{ margin: 0 }}>Salve este link agora: por segurança, ele não é exibido novamente. Quem o tiver pode ver a sua agenda; se vazar, gere outro.</p>
              <div className="ag-ical-acoes">
                <button type="button" className="btn primary" onClick={copiar} data-testid="agenda-ical-copiar"><Copy className="ic" />Copiar link</button>
                {modo !== "desktop" && <a className="btn" href={link.url_webcal} data-testid="agenda-ical-webcal"><DeviceMobile className="ic" />Abrir no calendário</a>}
              </div>
            </>
          ) : ativo ? (
            <p className="alert" role="status" style={{ margin: 0 }} data-testid="agenda-ical-ativo">
              Você tem um link ativo, criado em {criadoEm ? quando(criadoEm) : "—"}
              {ultimoAcesso ? `; último acesso em ${quando(ultimoAcesso)}` : "; ainda sem acessos"}. Ele não é exibido novamente. Para assinar em outro aparelho, gere um novo link.
            </p>
          ) : (
            <p style={{ margin: 0, color: "var(--text-2)" }}>Você ainda não tem um link. Gere um link e cole no seu calendário.</p>
          )}
          {!falhou && <div className="ag-ical-acoes">
            {!ativo && !link && <button type="button" className="btn primary" onClick={() => gerar.mutate()} disabled={gerar.isPending} data-testid="agenda-ical-gerar">Gerar link</button>}
            {(ativo || link) && <button type="button" className="btn" onClick={novoLink} disabled={gerar.isPending} data-testid="agenda-ical-novo">Gerar novo link</button>}
            {(ativo || link) && <button type="button" className="btn danger" onClick={() => revogar.mutate()} disabled={revogar.isPending} data-testid="agenda-ical-revogar">Revogar link</button>}
          </div>}
        </div>
      </Modal>
      {node}
    </>
  );
}
