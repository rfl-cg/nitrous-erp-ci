import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
// os campos de e-mail e de senha do ERP (dependem só do React e dos ícones)
import { EmailInput } from "../../../web/src/ui/EmailInput";
import { SenhaInput } from "../../../web/src/ui/SenhaInput";
import { msgErro, entrar, entrarComPasskey, passkeyLigada, verificarCodigo, type Verificacao } from "../api";
import { Icone } from "../ui";
import { passkeyCancelada, temPasskey } from "../webauthn";

/**
 * Entrada do console: e-mail e senha da conta do ERP, depois o código do aplicativo autenticador (obrigatório). `aoTentar` aparece
 * quando a abertura falhou com o servidor fora (ROB-46): «Tentar de novo» confere a sessão outra vez, sem recarregar a página.
 */
export function Login({ aviso, aoEntrar, aoTentar }: { aviso?: string; aoEntrar: () => void; aoTentar?: () => void }) {
  const [email, setEmail] = useState("");
  const [senha, setSenha] = useState("");
  const [ver, setVer] = useState<Verificacao | null>(null);
  const [digitos, setDigitos] = useState<string[]>(Array(6).fill(""));
  const [recuperacao, setRecuperacao] = useState(false);
  const [rec, setRec] = useState("");
  const [erro, setErro] = useState(aviso ?? "");
  const [ocupado, setOcupado] = useState(false);
  const caixas = useRef<(HTMLInputElement | null)[]>([]);
  // desligada por padrão: até o servidor dizer que está ligada, o botão fica como «em breve»
  const [passkey, setPasskey] = useState(false);
  useEffect(() => {
    if (temPasskey()) void passkeyLigada().then(setPasskey);
  }, []);

  async function comPasskey() {
    setErro("");
    setOcupado(true);
    try {
      await entrarComPasskey();
      aoEntrar();
    } catch (x) {
      setErro(passkeyCancelada(x) ? "A passkey foi cancelada ou o tempo expirou. Tente novamente ou entre com a senha." : msgErro(x, "Não foi possível entrar com a passkey."));
    } finally {
      setOcupado(false);
    }
  }

  async function primeira(e: FormEvent) {
    e.preventDefault();
    setErro("");
    setOcupado(true);
    try {
      const v = await entrar(email.trim(), senha);
      if (!v) return aoEntrar(); // sem segunda etapa: o console confere e recusa se faltar
      if (v.tipo === "configurar") setErro("Antes de entrar, ative a verificação em duas etapas na sua conta do ERP e retorne a esta tela.");
      else setVer(v);
    } catch (x) {
      setErro(msgErro(x, "Não foi possível entrar. Tente novamente."));
    } finally {
      setOcupado(false);
    }
  }

  async function segunda(e: FormEvent) {
    e.preventDefault();
    if (!ver) return;
    const codigo = recuperacao ? rec.trim() : digitos.join("");
    if (!codigo) return setErro("Informe o código.");
    setErro("");
    setOcupado(true);
    try {
      await verificarCodigo(ver.desafio, codigo);
      aoEntrar();
    } catch (x) {
      setErro(msgErro(x, "Não foi possível verificar o código."));
      setDigitos(Array(6).fill(""));
      caixas.current[0]?.focus();
    } finally {
      setOcupado(false);
    }
  }

  const digitar = (i: number, v: string) => {
    const so = v.replace(/\D/g, "");
    if (so.length > 1) {
      // colar o código inteiro
      const novo = so.slice(0, 6).split("");
      setDigitos([...novo, ...Array(6 - novo.length).fill("")]);
      caixas.current[Math.min(novo.length, 5)]?.focus();
      return;
    }
    setDigitos((d) => d.map((x, k) => (k === i ? so : x)));
    if (so && i < 5) caixas.current[i + 1]?.focus();
  };
  const tecla = (i: number, e: KeyboardEvent) => {
    if (e.key === "Backspace" && !digitos[i] && i > 0) caixas.current[i - 1]?.focus();
  };

  return (
    <section className="login scr" aria-labelledby="lg-h">
      <div className="login-card">
        <div className="brand">
          <span className="mark" aria-hidden="true">N</span>
          <span>
            Nitrous · Plataforma<small>Console do dono</small>
          </span>
        </div>
        <div>
          <h1 id="lg-h">Entrar no console</h1>
          <p className="t2" style={{ marginTop: 6 }}>
            Acesso restrito ao dono da plataforma. Cada novo acesso gera um aviso por e-mail.
          </p>
        </div>
        {!ver ? (
          <form onSubmit={primeira} style={{ display: "grid", gap: 12 }} autoComplete="on">
            <div className="field">
              <label htmlFor="lg-email">E-mail</label>
              <EmailInput id="lg-email" className="in" type="email" name="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} data-foco />
            </div>
            <div className="field">
              <label htmlFor="lg-senha">Senha</label>
              <SenhaInput id="lg-senha" className="in" name="senha" autoComplete="current-password" required value={senha} onChange={(e) => setSenha(e.target.value)} />
            </div>
            <div className="form-err" role="alert">{erro}</div>
            {aoTentar ? (
              <button className="btn wide" type="button" onClick={aoTentar}>
                Tentar novamente
              </button>
            ) : null}
            <button className="btn primary wide" type="submit" aria-busy={ocupado} disabled={ocupado}>
              Continuar
            </button>
            {passkey ? (
              <button className="btn wide" type="button" disabled={ocupado} onClick={() => void comPasskey()}>
                <Icone nome="key" />
                Entrar com passkey
              </button>
            ) : (
              <button className="btn wide" type="button" aria-disabled="true" title="A passkey será disponibilizada em etapa futura; o segundo fator atual é o aplicativo autenticador" onClick={(e) => e.preventDefault()}>
                <Icone nome="key" />
                Entrar com passkey (em breve)
              </button>
            )}
          </form>
        ) : (
          <form onSubmit={segunda} style={{ display: "grid", gap: 12 }} autoComplete="off">
            <div className="shield">
              <Icone nome="shield" />
              <span>
                Senha conferida para <b>{ver.email}</b>. Falta o segundo fator.
              </span>
            </div>
            {!recuperacao ? (
              <fieldset style={{ border: 0, padding: 0, margin: 0 }}>
                <legend className="field" style={{ marginBottom: 8 }}>
                  Código de 6 dígitos do aplicativo autenticador
                </legend>
                <div className="code">
                  {digitos.map((d, i) => (
                    <input key={i} ref={(el) => { caixas.current[i] = el; }} inputMode="numeric" autoComplete="one-time-code" maxLength={6} aria-label={`Dígito ${i + 1}`} value={d} onChange={(e) => digitar(i, e.target.value)} onKeyDown={(e) => tecla(i, e)} data-foco={i === 0 ? true : undefined} />
                  ))}
                </div>
              </fieldset>
            ) : (
              <label className="field">
                Código de recuperação
                <input className="in" value={rec} onChange={(e) => setRec(e.target.value)} placeholder="XXXX-XXXX" autoComplete="off" data-foco />
              </label>
            )}
            <div className="form-err" role="alert">{erro}</div>
            <button className="btn primary wide" type="submit" aria-busy={ocupado} disabled={ocupado}>
              Verificar código
            </button>
            <button className="btn ghost" type="button" onClick={() => { setRecuperacao((r) => !r); setErro(""); }}>
              {recuperacao ? "Usar o código do aplicativo" : "Usar um código de recuperação"}
            </button>
          </form>
        )}
        <p className="hint" style={{ margin: 0 }}>
          Sessão curta: expira algumas horas após a entrada. Todas as ações são registradas na auditoria.
        </p>
      </div>
    </section>
  );
}
