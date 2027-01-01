import { ehStatus, msgErroSimples, temErrosDeCampo } from "../lib/erro";
import { ApiError } from "@nitrous/api-client";
import { Link } from "@tanstack/react-router";
import { useEffect, useState, type FormEvent } from "react";
import { celular } from "../lib/celular";
import { api } from "../lib/session";
import { esperaDe, mensagemCodigo, ReenvioCodigo, useContagem } from "../ui/CodigoPartes";
import { Button, Field, Input } from "../ui/ui";
import { SenhaInput } from "../ui/SenhaInput";
import { AuthLayout } from "./Auth";
import { digits } from "../lib/format";
import "../ui/duas-etapas.css"; // as abas «por e-mail / por código» (.whatsapp-abas)

/** Pede o link para redefinir a senha (e-mail) ou o código (WhatsApp). A resposta é a mesma exista o e-mail ou não. */
export function EsqueciSenha() {
  const [email, setEmail] = useState("");
  const [msg, setMsg] = useState("");
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [codigoOk, setCodigoOk] = useState(false);
  const [modo, setModo] = useState<"email" | "codigo">("email");
  useEffect(() => {
    celular.disponivel().then((r) => setCodigoOk(r.disponivel), () => setCodigoOk(false));
  }, []);
  const enviar = async (e: FormEvent) => {
    e.preventDefault();
    setErro("");
    setEnviando(true);
    try {
      const r = await api.call(api.client.POST("/auth/senha/esqueci", { body: { email } }));
      setMsg(r.mensagem);
    } catch (err) {
      setErro(msgErroSimples(err, "Não foi possível enviar agora. Tente novamente."));
    } finally {
      setEnviando(false);
    }
  };
  const abas = codigoOk && !msg && (
    <div className="whatsapp-abas" role="group" aria-label="Forma de recebimento">
      <button type="button" aria-pressed={modo === "email"} onClick={() => setModo("email")} data-testid="esqueci-aba-email">Link por e-mail</button>
      <button type="button" aria-pressed={modo === "codigo"} onClick={() => setModo("codigo")} data-testid="esqueci-aba-codigo">Receber um código</button>
    </div>
  );
  if (modo === "codigo" && codigoOk)
    return (
      <AuthLayout title="Esqueci a senha" sub="Informe o e-mail da sua conta. Se estiver cadastrado, um código será enviado por WhatsApp (se for o canal selecionado) ou por e-mail.">
        {abas}
        <EsqueciPorCodigo emailInicial={email} onEmail={setEmail} />
        <p className="auth-alt">
          <Link to="/login">Voltar para entrar</Link>
        </p>
      </AuthLayout>
    );
  return (
    <AuthLayout title="Esqueci a senha" sub="Informe o e-mail da sua conta. Se estiver cadastrado, um link para definir uma nova senha será enviado.">
      {abas}
      {msg ? (
        <div className="alert ok" role="status">
          {msg}
        </div>
      ) : (
        <form onSubmit={enviar} className="auth-form">
          <Field label="E-mail">
            <Input kind="email" type="email" enterKeyHint="go" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} autoFocus placeholder="voce@empresa.com.br" />
          </Field>
          {erro && (
            <div className="alert" role="alert">
              {erro}
            </div>
          )}
          <Button className="primary big" carregando={enviando} disabled={enviando}>
            {enviando ? "Enviando…" : "Enviar link"}
          </Button>
        </form>
      )}
      <p className="auth-alt">
        <Link to="/login">Voltar para entrar</Link>
      </p>
    </AuthLayout>
  );
}

/**
 * Recuperar a senha por código: o e-mail, a mesma mensagem com ou sem conta (o destino nunca é mostrado, nem mascarado, antes de a
 * pessoa provar que o tem), e então o código de 6 dígitos com a senha nova.
 */
function EsqueciPorCodigo({ emailInicial, onEmail }: { emailInicial: string; onEmail: (e: string) => void }) {
  const [email, setEmail] = useState(emailInicial);
  const [pediu, setPediu] = useState("");
  const [codigo, setCodigo] = useState("");
  const [senha, setSenha] = useState("");
  const [confirma, setConfirma] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const [busy, setBusy] = useState(false);
  const [pronto, setPronto] = useState(false);
  const [restante, iniciar] = useContagem();

  const pedir = async (e?: FormEvent) => {
    e?.preventDefault();
    if (busy) return;
    setErro("");
    setBusy(true);
    try {
      const r = await celular.esqueciCodigo(email);
      setPediu(r.mensagem);
      iniciar(60);
      onEmail(email);
    } catch (err) {
      setErro(mensagemCodigo(err));
      if (ehStatus(err, 429)) iniciar(esperaDe(err) || 60);
    } finally {
      setBusy(false);
    }
  };
  const redefinir = async (e: FormEvent) => {
    e.preventDefault();
    setErro("");
    setErros({});
    if (senha !== confirma) {
      setErros({ confirma: "As senhas não conferem." });
      return;
    }
    setBusy(true);
    try {
      await celular.redefinirCodigo(email, codigo, senha);
      setPronto(true);
    } catch (err) {
      if (err instanceof ApiError && temErrosDeCampo(err)) setErros(err.fields);
      else setErro(mensagemCodigo(err));
    } finally {
      setBusy(false);
    }
  };

  if (pronto)
    return (
      <>
        <div className="alert ok" role="status" data-testid="esqueci-codigo-pronto">Senha redefinida. Use a nova senha para entrar. Por segurança, as sessões abertas foram encerradas.</div>
        <Link className="btn primary big" to="/login">Entrar</Link>
      </>
    );
  if (!pediu)
    return (
      <form onSubmit={pedir} className="auth-form">
        <Field label="E-mail">
          <Input kind="email" type="email" enterKeyHint="go" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} autoFocus placeholder="voce@empresa.com.br" data-testid="esqueci-codigo-email" />
        </Field>
        {erro && <div className="alert" role="alert">{erro}</div>}
        <Button className="primary big" carregando={busy} data-testid="esqueci-codigo-enviar">Enviar código</Button>
      </form>
    );
  return (
    <form onSubmit={redefinir} className="auth-form">
      <div className="alert ok" role="status" data-testid="esqueci-codigo-msg">{pediu}</div>
      <Field label="Código recebido (WhatsApp ou e-mail)" error={erros.codigo}>
        <Input inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]*" maxLength={6} required value={codigo} onChange={(e) => setCodigo(digits(e.target.value, 6))} placeholder="000000" autoFocus data-testid="esqueci-codigo-codigo" />
      </Field>
      <Field label="Nova senha" error={erros.senha} hint="Pelo menos 8 caracteres.">
        <SenhaInput autoComplete="new-password" required value={senha} onChange={(e) => setSenha(e.target.value)} data-testid="esqueci-codigo-senha" />
      </Field>
      <Field label="Confirme a senha" error={erros.confirma}>
        <SenhaInput autoComplete="new-password" required value={confirma} onChange={(e) => setConfirma(e.target.value)} data-testid="esqueci-codigo-confirma" />
      </Field>
      {erro && <div className="alert" role="alert">{erro}</div>}
      <Button className="primary big" carregando={busy} disabled={codigo.length !== 6} data-testid="esqueci-codigo-redefinir">Redefinir senha</Button>
      <ReenvioCodigo restante={restante} ocupado={busy} onReenviar={() => pedir()} />
    </form>
  );
}

/** Escolhe a senha nova com o token do link (`/redefinir-senha?token=...`). */
export function RedefinirSenha() {
  // o token sai da barra de endereço assim que é lido (histórico e cabeçalhos não o guardam)
  const [token] = useState(() => new URLSearchParams(window.location.search).get("token") ?? "");
  // link do convite por e-mail (E-04): o mesmo resgate, com a conversa de quem ainda não tem senha
  const [convite] = useState(() => new URLSearchParams(window.location.search).get("convite") === "1");
  useEffect(() => {
    if (window.location.search) window.history.replaceState(null, "", window.location.pathname);
    // o servidor de produção já manda Referrer-Policy: no-referrer; a meta cobre o desenvolvimento
    const meta = document.createElement("meta");
    meta.name = "referrer";
    meta.content = "no-referrer";
    document.head.appendChild(meta);
    return () => meta.remove();
  }, []);
  const [senha, setSenha] = useState("");
  const [confirma, setConfirma] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [pronto, setPronto] = useState(false);
  const enviar = async (e: FormEvent) => {
    e.preventDefault();
    setErro("");
    setErros({});
    if (senha !== confirma) {
      setErros({ confirma: "As senhas não conferem." });
      return;
    }
    setEnviando(true);
    try {
      await api.call(api.client.POST("/auth/senha/redefinir", { body: { token, senha } }));
      setPronto(true);
    } catch (err) {
      if (err instanceof ApiError) {
        setErros(err.fields);
        if (!temErrosDeCampo(err)) setErro(err.message);
      } else setErro("Não foi possível redefinir agora. Tente novamente.");
    } finally {
      setEnviando(false);
    }
  };
  if (pronto)
    return (
      <AuthLayout title={convite ? "Senha definida" : "Senha redefinida"} sub={convite ? "Senha definida. Acesse com a nova senha." : "Senha definida. Use a nova senha para entrar. Por segurança, as sessões abertas foram encerradas."}>
        <Link className="btn primary big" to="/login">
          Entrar
        </Link>
      </AuthLayout>
    );
  if (!token || erros.token)
    return (
      <AuthLayout title="Link inválido" sub="">
        <div className="alert" role="alert">
          {erros.token ?? "Este link está incompleto. Solicite um novo link para redefinir a senha."}
        </div>
        <p className="auth-alt">
          <Link to="/esqueci-senha">Solicitar novo link</Link>
        </p>
      </AuthLayout>
    );
  return (
    <AuthLayout title={convite ? "Defina a sua senha" : "Nova senha"} sub={convite ? "Você foi convidado para o Nitrous ERP. Defina a senha que será usada para entrar." : "Defina uma nova senha para a sua conta."}>
      <form onSubmit={enviar} className="auth-form">
        <Field label={convite ? "Senha" : "Nova senha"} error={erros.senha} hint="Pelo menos 8 caracteres.">
          <SenhaInput autoComplete="new-password" required value={senha} onChange={(e) => setSenha(e.target.value)} autoFocus />
        </Field>
        <Field label="Confirme a senha" error={erros.confirma}>
          <SenhaInput autoComplete="new-password" required value={confirma} onChange={(e) => setConfirma(e.target.value)} />
        </Field>
        {erro && (
          <div className="alert" role="alert">
            {erro}
          </div>
        )}
        <Button className="primary big" carregando={enviando} disabled={enviando}>
          {enviando ? "Salvando…" : convite ? "Definir senha" : "Redefinir senha"}
        </Button>
      </form>
    </AuthLayout>
  );
}
