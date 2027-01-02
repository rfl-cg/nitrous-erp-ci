// Segunda etapa da entrada (YT-04): código do aplicativo autenticador ou de recuperação, ou, quando o grupo exige e a pessoa ainda
// não ligou, ligar a verificação antes de entrar. Carregada só quando a senha estava certa e a verificação é necessária.
import type { Schemas } from "@nitrous/api-client";
import { ehStatus } from "../lib/erro";
import { useEffect, useRef, useState } from "react";
import { celular } from "../lib/celular";
import { duasEtapas } from "../lib/duas-etapas";
import { session } from "../lib/session";
import { Aviso, CampoCodigo, ListaCodigos, mensagemDoCodigo, QrEChave } from "../ui/DuasEtapasPartes";
import { esperaDe, mensagemCodigo, ReenvioCodigo, textoEnvio, useContagem } from "../ui/CodigoPartes";
import { Button, Spinner, useToast } from "../ui/ui";
import { AuthLayout } from "./Auth";

type Props = {
  verificacao: Schemas["VerificacaoPendente"];
  /**
   * A entrada terminou: quem chamou segue (confirmar e-mail, voltar ao OAuth ou ir para o início). Resolve quando a tela nova montou ou,
   * se a volta ao OAuth não aconteceu, quando esta precisa voltar a aceitar o clique (ROB-141): até lá ela fica ocupada.
   */
  onConcluir: (confirmacao?: Schemas["ConfirmacaoEmail"]) => Promise<void>;
  /** Voltar para o e-mail e a senha. */
  onTrocar: () => void;
};

const iniciais = (email: string) => email.slice(0, 2).toUpperCase();

function Quem({ email, ocupado, onTrocar }: { email: string; ocupado: boolean; onTrocar: () => void }) {
  return (
    <div className="dfa-quem">
      <span className="av" aria-hidden="true">{iniciais(email)}</span>
      <span>{email}</span>
      <button type="button" className="dfa-link" disabled={ocupado} onClick={onTrocar} style={{ justifySelf: "auto" }}>Alterar</button>
    </div>
  );
}

export default function VerificacaoEntrada(props: Props) {
  return props.verificacao.tipo === "configurar" ? <Configurar {...props} /> : <PedirCodigo {...props} />;
}

function PedirCodigo({ verificacao, onConcluir, onTrocar }: Props) {
  const toast = useToast();
  const [recuperacao, setRecuperacao] = useState(false);
  const [codigo, setCodigo] = useState("");
  const [erro, setErro] = useState("");
  const [bloqueado, setBloqueado] = useState(false);
  const [expirou, setExpirou] = useState(false);
  const [busy, setBusy] = useState(false);
  // Código enviado por WhatsApp ou e-mail (opcional): o aplicativo continua o método recomendado
  const metodos = verificacao.metodos ?? ["app"];
  const temEnviado = metodos.includes("enviado");
  const temApp = metodos.includes("app");
  const [porEnviado, setPorEnviado] = useState(!temApp && temEnviado);
  const [codigoEnviado, setCodigoEnviado] = useState(false);
  const [onde, setOnde] = useState("");
  const [restante, iniciar] = useContagem();

  const enviarCodigo = async () => {
    if (busy) return;
    setBusy(true);
    setErro("");
    try {
      const r = await celular.codigoEntrada(verificacao.desafio);
      setCodigoEnviado(true);
      setOnde(textoEnvio(r));
      iniciar(r.reenvio_em);
    } catch (e) {
      if (ehStatus(e, 401)) setExpirou(true);
      else {
        const w = esperaDe(e);
        if (w) iniciar(w);
        setErro(mensagemCodigo(e));
      }
    } finally {
      setBusy(false);
    }
  };

  const enviar = async (c = codigo) => {
    if (busy || bloqueado) return;
    setBusy(true);
    setErro("");
    try {
      const r = await session.entrarComCodigo(verificacao.desafio, c, porEnviado ? "enviado" : "app");
      if (r.recuperacaoRestantes !== undefined) toast(`Você usou um código de recuperação. ${r.recuperacaoRestantes === 1 ? "Resta 1." : `Restam ${r.recuperacaoRestantes}.`}`);
      await onConcluir(r.confirmacao);
      setBusy(false);
    } catch (e) {
      if (ehStatus(e, 429, 403)) {
        setBloqueado(true);
        setErro(e.message);
      }
      else if (ehStatus(e, 401)) setExpirou(true);
      else setErro(mensagemDoCodigo(e));
      setCodigo("");
      setBusy(false);
    }
  };
  const completo = recuperacao ? codigo.length === 9 : codigo.length === 6;

  return (
    <AuthLayout title={recuperacao ? "Código de recuperação" : "Verificação em duas etapas"} sub={recuperacao ? "Use um dos códigos salvos ao ativar a verificação. Cada código é válido uma única vez." : porEnviado ? (onde || `Um código de 6 dígitos será enviado para ${verificacao.destino ?? "você"}.`) : "Digite o código de 6 dígitos do aplicativo autenticador."}>
      <form className="dfa-auth" onSubmit={(e) => (e.preventDefault(), completo && enviar())}>
        <Quem email={verificacao.email} ocupado={busy} onTrocar={onTrocar} />
        {porEnviado && !codigoEnviado ? (
          <>
            <p className="dfa-texto">Um código será enviado {verificacao.canal === "whatsapp" ? "por WhatsApp" : "por e-mail"} para <b data-testid="dfa-codigo-destino">{verificacao.destino}</b>. Se o WhatsApp falhar, o envio é feito por e-mail.</p>
            {erro && !bloqueado && <Aviso tipo="dan">{erro}</Aviso>}
            <Button type="button" className="primary big" carregando={busy} disabled={expirou} onClick={enviarCodigo} data-testid="dfa-codigo-enviar">Enviar código</Button>
            {temApp && <button type="button" className="dfa-link" onClick={() => (setPorEnviado(false), setErro(""))} data-testid="dfa-usar-app">Usar o aplicativo autenticador (recomendado)</button>}
          </>
        ) : (
        <>
        <CampoCodigo valor={codigo} onChange={(v) => (setCodigo(v), setErro(""))} recuperacao={recuperacao} erro={bloqueado ? "" : erro} desabilitado={busy || bloqueado || expirou} onCompleto={enviar} dica={recuperacao ? "Formato XXXX-XXXX. Maiúsculas e minúsculas são indiferentes." : undefined} />
        {porEnviado && <ReenvioCodigo restante={restante} ocupado={busy} onReenviar={enviarCodigo} />}
        {bloqueado && <Aviso tipo="dan"><b>Muitas tentativas com código incorreto.</b> {erro || "Aguarde alguns minutos e tente novamente."}</Aviso>}
        {expirou && <Aviso tipo="dan"><b>A verificação expirou.</b> Volte e entre novamente com o e-mail e a senha.</Aviso>}
        {expirou ? (
          <Button type="button" className="primary big" onClick={onTrocar}>Voltar para entrar</Button>
        ) : (
          <Button className="primary big" carregando={busy} disabled={bloqueado || !completo} data-testid="dfa-entrar">{recuperacao ? "Entrar" : "Confirmar"}</Button>
        )}
        {!porEnviado && <button type="button" className="dfa-link" onClick={() => (setRecuperacao(!recuperacao), setCodigo(""), setErro(""))} data-testid="dfa-alternar">
          {recuperacao ? "Usar o aplicativo autenticador" : "Usar um código de recuperação"}
        </button>}
        {porEnviado && temApp && <button type="button" className="dfa-link" onClick={() => (setPorEnviado(false), setCodigo(""), setErro(""))} data-testid="dfa-usar-app">Usar o aplicativo autenticador (recomendado)</button>}
        {!porEnviado && temEnviado && !recuperacao && <button type="button" className="dfa-link" onClick={() => (setPorEnviado(true), setCodigoEnviado(false), setCodigo(""), setErro(""))} data-testid="dfa-usar-enviado">Receber um código por {verificacao.canal === "whatsapp" ? "WhatsApp" : "e-mail"}</button>}
        {!recuperacao && <p className="dfa-alt">Perdeu o celular e os códigos? Solicite ao administrador da empresa a redefinição da sua verificação.</p>}
        </>
        )}
      </form>
    </AuthLayout>
  );
}

function Configurar({ verificacao, onConcluir, onTrocar }: Props) {
  const [config, setConfig] = useState<Awaited<ReturnType<typeof duasEtapas.configurarEntrada>> | null>(null);
  const [falhou, setFalhou] = useState("");
  const [codigo, setCodigo] = useState("");
  const [erro, setErro] = useState("");
  const [busy, setBusy] = useState(false);
  const [entrada, setEntrada] = useState<Schemas["Tokens"] | null>(null);
  const [guardei, setGuardei] = useState(false);
  const pediu = useRef(false);

  useEffect(() => {
    if (pediu.current) return; // cada pedido troca o segredo pendente: um só por tela
    pediu.current = true;
    duasEtapas.configurarEntrada(verificacao.desafio).then(setConfig, (e) => setFalhou(ehStatus(e, 401) ? "A verificação expirou. Volte e entre novamente com o e-mail e a senha." : mensagemDoCodigo(e)));
  }, [verificacao.desafio]);

  const confirmar = async (c = codigo) => {
    if (busy) return;
    setBusy(true);
    setErro("");
    try {
      setEntrada(await session.ligarNaEntrada(verificacao.desafio, c));
    } catch (e) {
      setErro(ehStatus(e, 429, 403) ? e.message : mensagemDoCodigo(e));
      setCodigo("");
    } finally {
      setBusy(false);
    }
  };
  const concluir = async () => {
    if (!entrada) return;
    setBusy(true);
    try {
      await onConcluir(await session.aceitarEntrada(entrada));
      setBusy(false);
    } catch (e) {
      setErro(mensagemDoCodigo(e));
      setBusy(false);
    }
  };

  if (entrada) {
    return (
      <AuthLayout title="Armazene os códigos de recuperação" sub="A verificação está ativada. Armazene os códigos antes de entrar.">
        <div className="dfa-auth" data-testid="dfa-entrada-codigos">
          <ListaCodigos codigos={entrada.codigos_recuperacao ?? []} guardei={guardei} onGuardei={setGuardei} />
          {erro && <Aviso tipo="dan">{erro}</Aviso>}
          <Button className="primary big" carregando={busy} disabled={!guardei} onClick={concluir} data-testid="dfa-concluir">Entrar</Button>
        </div>
      </AuthLayout>
    );
  }
  return (
    <AuthLayout title="Ative a verificação para continuar" sub={<>O seu grupo <b style={{ color: "var(--text)" }}>{verificacao.grupo}</b> exige a verificação em duas etapas. O processo leva cerca de um minuto.</>}>
      <form className="dfa-auth" onSubmit={(e) => (e.preventDefault(), codigo.length === 6 && confirmar())}>
        {falhou ? (
          <>
            <Aviso tipo="dan">{falhou}</Aviso>
            <Button type="button" className="primary big" onClick={onTrocar}>Voltar para entrar</Button>
          </>
        ) : !config ? (
          <Spinner />
        ) : (
          <>
            <QrEChave config={config} />
            <CampoCodigo valor={codigo} onChange={(v) => (setCodigo(v), setErro(""))} erro={erro} desabilitado={busy} onCompleto={confirmar} dica="Digite o código que aparece no aplicativo depois de ler o QR code." />
            <Button className="primary big" carregando={busy} disabled={codigo.length !== 6} data-testid="dfa-entrar">Confirmar e ver os códigos de recuperação</Button>
            <button type="button" className="dfa-link" onClick={onTrocar}>Sair</button>
          </>
        )}
      </form>
    </AuthLayout>
  );
}
