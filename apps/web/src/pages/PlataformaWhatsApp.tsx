import { ehNaoEncontrado, msgErro } from "../lib/erro";
import "./plataforma-whatsapp.css";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { celular } from "../lib/celular";
import { Button, Field, Input, Modal, Spinner, useToast } from "../ui/ui";
import { SenhaInput } from "../ui/SenhaInput";
import { ErroOpcoes } from "../ui/ErroCarregar";
import { digits } from "../lib/format";

const rotulos: Record<string, string> = {
  conectado: "Conectado",
  conectando: "Aguardando a leitura do QR code",
  desconectado: "Desconectado",
  ausente: "Ainda não conectado",
  indisponivel: "Evolution API sem resposta",
};

/**
 * Número de WhatsApp da plataforma (WA-01): um número só, do dono do produto, envia os códigos de todas as empresas. Só quem está em
 * NITROUS_ADMIN_PRODUTO_EMAILS entra; para os demais a API responde 403. Conectar mostra o QR code da Evolution API.
 */
export function PlataformaWhatsApp() {
  const toast = useToast();
  const qc = useQueryClient();
  const [passo, setPasso] = useState<"conectar" | "desconectar" | null>(null);
  const [senha, setSenha] = useState("");
  const [codigo, setCodigo] = useState("");
  const conta = useQuery({ queryKey: ["celular-estado"], queryFn: celular.estado, retry: false });
  const [passoErro, setPassoErro] = useState("");
  const [qr, setQr] = useState<{ imagem: string; codigo: string } | null>(null);
  const [erro, setErro] = useState("");
  const estado = useQuery({
    queryKey: ["plataforma-whatsapp"],
    queryFn: celular.plataformaEstado,
    retry: false,
    refetchInterval: (q) => (q.state.data && !q.state.data.conectado && qr ? 4000 : false),
  });
  const fecharPasso = () => {
    setPasso(null);
    setSenha("");
    setCodigo("");
    setPassoErro("");
  };
  const conectar = useMutation({
    mutationFn: () => celular.plataformaConectar(senha, codigo || undefined),
    onSuccess: (r) => {
      fecharPasso();
      setErro("");
      setQr(r.imagem || r.codigo ? { imagem: r.imagem, codigo: r.codigo } : null);
      qc.invalidateQueries({ queryKey: ["plataforma-whatsapp"] });
    },
    onError: (e) => setPassoErro(msgErro(e, "Não foi possível agora. Tente novamente.")),
  });
  const desconectar = useMutation({
    mutationFn: () => celular.plataformaDesconectar(senha, codigo || undefined),
    onSuccess: () => {
      fecharPasso();
      setErro("");
      setQr(null);
      qc.invalidateQueries({ queryKey: ["plataforma-whatsapp"] });
      toast("WhatsApp desconectado. Os códigos são enviados por e-mail.");
    },
    onError: (e) => setPassoErro(msgErro(e, "Não foi possível agora. Tente novamente.")),
  });

  const e = estado.data;
  const proibido = ehNaoEncontrado(estado.error);
  const conectado = !!e?.conectado;

  return (
    <div className="plataforma-wa" data-testid="plataforma-whatsapp">
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Plataforma</div>
          <h1>WhatsApp dos códigos de verificação</h1>
        </div>
        <div className="actions">
          <button className="btn" onClick={() => estado.refetch()} disabled={estado.isFetching} data-testid="plataforma-wa-atualizar">Atualizar</button>
        </div>
      </div>
      <p className="muted pwa-intro">
        Este número envia os códigos de recuperação de senha e de acesso de todas as empresas. Se for desconectado, os códigos são enviados imediatamente por e-mail.
      </p>
      {estado.isPending && <Spinner />}
      {proibido && <div className="pwa-erro" role="alert">Esta tela não está disponível para a sua conta.</div>}
      {estado.error && !proibido && <div className="pwa-erro" role="alert">Não foi possível carregar o estado.</div>}
      {e && !e.disponivel && (
        <section className="pwa-card" aria-label="WhatsApp desativado">
          <b>WhatsApp desativado neste ambiente</b>
          <p className="muted">Configure NITROUS_WHATSAPP_PROVEDOR=evolution (veja docs/modulos/whatsapp-codigos.md). Enquanto isso, os códigos são enviados apenas por e-mail.</p>
        </section>
      )}
      {e?.disponivel && (
        <>
          <section className="pwa-card reveal" aria-label="Estado da conexão">
            <div className="pwa-estado">
              <span className={`pwa-bolinha ${conectado ? "on" : e.situacao === "indisponivel" ? "warn" : ""}`} aria-hidden="true" />
              <div>
                <b data-testid="plataforma-wa-situacao">{rotulos[e.situacao] ?? e.situacao}</b>
                <small className="muted">Provedor: {e.provedor}</small>
              </div>
            </div>
            {erro && <div className="pwa-erro" role="alert">{erro}</div>}
            <div className="pwa-acoes">
              {!conectado && (
                <Button className="primary" carregando={conectar.isPending} onClick={() => setPasso("conectar")} data-testid="plataforma-wa-conectar">
                  {qr ? "Gerar outro QR code" : "Conectar por QR code"}
                </Button>
              )}
              {(conectado || e.situacao === "conectando") && (
                <Button className="danger" onClick={() => setPasso("desconectar")} data-testid="plataforma-wa-desconectar">
                  Desconectar
                </Button>
              )}
            </div>
          </section>
          {!conectado && qr && (
            <section className="pwa-card pwa-qr reveal" aria-label="QR code" data-testid="plataforma-wa-qr">
              <b>Leia com o celular do número</b>
              <ol>
                <li>No WhatsApp, abra Configurações › Aparelhos conectados.</li>
                <li>Toque em «Conectar um aparelho» e aponte a câmera para o QR code.</li>
              </ol>
              {qr.imagem && <img src={qr.imagem} alt="QR code para conectar o WhatsApp" width={256} height={256} />}
              {qr.codigo && <p className="muted">Código de pareamento: <b>{qr.codigo}</b></p>}
              <small className="muted">O QR code expira em cerca de um minuto; gere outro se necessário. Esta tela atualiza o estado automaticamente.</small>
            </section>
          )}
        </>
      )}
      <Modal
        open={!!passo}
        onClose={fecharPasso}
        title={passo === "desconectar" ? "Desconectar o WhatsApp?" : "Conectar o WhatsApp"}
        footer={
          <>
            <button className="btn ghost" onClick={fecharPasso}>Cancelar</button>
            <Button
              className={passo === "desconectar" ? "danger" : "primary"}
              type="submit"
              form="pwa-passo"
              carregando={conectar.isPending || desconectar.isPending}
              disabled={!senha || (!!conta.data?.app_ligado && !codigo)}
              data-testid="plataforma-wa-passo-ok"
            >
              {passo === "desconectar" ? "Desconectar" : "Gerar QR code"}
            </Button>
          </>
        }
      >
        <form id="pwa-passo" className="pwa-passo" onSubmit={(ev) => (ev.preventDefault(), passo === "desconectar" ? desconectar.mutate() : conectar.mutate())}>
          <p className="muted">
            {passo === "desconectar" ? "Os códigos passam a ser enviados apenas por e-mail até o número ser conectado novamente. " : ""}Por segurança, confirme a sua identidade.
          </p>
          <Field label="Sua senha atual" error={passoErro && !/código/i.test(passoErro) ? passoErro : undefined}>
            <SenhaInput autoComplete="current-password" required value={senha} onChange={(x) => setSenha(x.target.value)} autoFocus data-testid="plataforma-wa-senha" />
          </Field>
          {/* UX-26: sem isto o campo do código do autenticador sumia e a confirmação falhava sem ter onde digitá-lo */}
          <ErroOpcoes q={conta} oque="a verificação em duas etapas da sua conta" />
          {conta.data?.app_ligado && (
            <Field label="Código do aplicativo autenticador" error={passoErro && /código/i.test(passoErro) ? passoErro : undefined}>
              <Input inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={codigo} onChange={(x) => setCodigo(digits(x.target.value, 6))} data-testid="plataforma-wa-codigo" />
            </Field>
          )}
        </form>
      </Modal>
    </div>
  );
}
