import { msgErroLocal } from "../lib/erro";
import { copiarTexto } from "../lib/copiar";
// Peças da verificação em duas etapas (YT-04), usadas pela janela da conta, pela entrada e pelo OAuth do MCP.
import { Check, Clock, Copy, DownloadSimple, Info, Warning } from "@phosphor-icons/react";
import { Fragment, useEffect, useRef, type ReactNode } from "react";
import { baixarArquivo, digits } from "../lib/format";
import { QR } from "./QR";
import { useToast } from "./ui";
import "./duas-etapas.css";

/** Aviso em caixa (informação, atenção ou erro). */
export function Aviso({ tipo = "info", children }: { tipo?: "info" | "warn" | "dan"; children: ReactNode }) {
  const Icone = tipo === "info" ? Info : tipo === "dan" ? Clock : Warning;
  return (
    <div className={`dfa-aviso ${tipo}`} role={tipo === "dan" ? "alert" : undefined}>
      <Icone className="ic" weight="bold" />
      <div>{children}</div>
    </div>
  );
}

/** Os três passos de ligar a verificação: aplicativo, confirmar, códigos. */
export function Passos({ n }: { n: 1 | 2 | 3 }) {
  return (
    <div className="dfa-passos" aria-label={`Etapa ${n} de 3`}>
      {["Aplicativo", "Confirmar", "Códigos"].map((l, i) => (
        <Fragment key={l}>
          {i > 0 && <span className="ln" />}
          <span className={i + 1 === n ? "on" : i + 1 < n ? "ok" : ""} aria-current={i + 1 === n ? "step" : undefined}>
            <i>{i + 1 < n ? <Check className="ic" weight="bold" /> : i + 1}</i>
            {l}
          </span>
        </Fragment>
      ))}
    </div>
  );
}

/**
 * Campo do código: 6 dígitos do aplicativo (teclado numérico, confere sozinho no 6º dígito) ou código de recuperação (XXXX-XXXX).
 * `erro` aparece junto do campo e o faz tremer uma vez (só com movimento liberado).
 */
export function CampoCodigo({ valor, onChange, recuperacao = false, erro, dica, desabilitado, onCompleto, id = "dfa-otp", autoFocus = true }: {
  valor: string;
  onChange: (v: string) => void;
  recuperacao?: boolean;
  erro?: string;
  dica?: string;
  desabilitado?: boolean;
  onCompleto?: (v: string) => void;
  id?: string;
  autoFocus?: boolean;
}) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (autoFocus) ref.current?.focus();
  }, [autoFocus, recuperacao]);
  const mudou = (bruto: string) => {
    if (recuperacao) {
      const s = bruto.toUpperCase().replace(/[^A-Z0-9]/g, "").slice(0, 8);
      onChange(s.length > 4 ? `${s.slice(0, 4)}-${s.slice(4)}` : s);
      return;
    }
    const s = digits(bruto, 6);
    onChange(s);
    if (s.length === 6) onCompleto?.(s);
  };
  return (
    <div className="dfa-field">
      <label htmlFor={id}>{recuperacao ? "Código de recuperação" : "Código de 6 dígitos"}</label>
      <input
        ref={ref}
        id={id}
        className={`dfa-otp${recuperacao ? " rec" : ""}${erro ? " bad dfa-shake" : ""}`}
        value={valor}
        disabled={desabilitado}
        onChange={(e) => mudou(e.target.value)}
        aria-invalid={erro ? true : undefined}
        aria-describedby={erro ? `${id}-err` : undefined}
        data-testid="dfa-codigo"
        {...(recuperacao
          ? { autoComplete: "off", autoCapitalize: "characters", spellCheck: false, maxLength: 9, placeholder: "XXXX-XXXX" }
          : { inputMode: "numeric" as const, autoComplete: "one-time-code", pattern: "[0-9]*", maxLength: 6, placeholder: "000000" })}
      />
      {erro ? (
        <div className="dfa-err" id={`${id}-err`} role="alert">
          <Warning className="ic" weight="bold" />
          {erro}
        </div>
      ) : dica ? (
        <div className="dfa-hint">{dica}</div>
      ) : null}
    </div>
  );
}


/** QR code e chave para digitar (passo 1). O QR fica sempre em fundo branco, para ler no tema escuro também. */
export function QrEChave({ config }: { config: { uri: string; segredo_formatado: string; conta: string } }) {
  const toast = useToast();
  return (
    <div className="dfa-qr-wrap">
      <div className="dfa-qr">
        <QR texto={config.uri} tamanho={156} alt="QR code para o aplicativo autenticador" />
      </div>
      <div className="dfa-col">
        <ol className="dfa-ol">
          <li>Abra um aplicativo autenticador no celular (Google Authenticator, Microsoft Authenticator, 1Password ou outro).</li>
          <li>Leia o QR code.</li>
          <li>Sem câmera? Digite a chave abaixo no aplicativo.</li>
        </ol>
        <div className="dfa-field">
          <span className="dfa-lb">Chave para digitar</span>
          <div className="dfa-chave">
            <code data-testid="dfa-chave">{config.segredo_formatado}</code>
            <button type="button" className="btn sm" onClick={async () => toast((await copiarTexto(config.segredo_formatado.replace(/ /g, ""))) ? "Chave copiada" : "Não foi possível copiar. Selecione e copie a chave.")}>
              <Copy className="ic" />
              Copiar
            </button>
          </div>
          <span className="dfa-hint">Conta: {config.conta}</span>
        </div>
      </div>
    </div>
  );
}

/** Os códigos de recuperação (passo 3): aparecem uma vez só, com Copiar e Baixar .txt; quem chama exige marcar que guardou. */
export function ListaCodigos({ codigos, guardei, onGuardei }: { codigos: string[]; guardei: boolean; onGuardei: (v: boolean) => void }) {
  const toast = useToast();
  const texto = codigos.join("\n");
  return (
    <>
      <Aviso tipo="warn">
        <b>Armazene estes códigos agora. Eles não serão exibidos novamente.</b> Cada código pode ser usado uma vez, em caso de perda do celular.
      </Aviso>
      <ol className="dfa-codes" aria-label="Códigos de recuperação" data-testid="dfa-codigos">
        {codigos.map((c, i) => (
          <li key={c}>
            <i>{i + 1}</i>
            <span>{c}</span>
          </li>
        ))}
      </ol>
      <div className="dfa-acoes">
        <button type="button" className="btn" onClick={async () => toast((await copiarTexto(texto)) ? "Códigos copiados" : "Não foi possível copiar. Selecione e copie os códigos.")}>
          <Copy className="ic" />
          Copiar
        </button>
        <button
          type="button"
          className="btn"
          onClick={() => {
            baixarArquivo(new Blob([`Nitrous: códigos de recuperação da verificação em duas etapas\nCada código serve uma vez.\n\n${texto}\n`], { type: "text/plain;charset=utf-8" }), "nitrous-codigos-recuperacao.txt");
            toast("Baixado: nitrous-codigos-recuperacao.txt");
          }}
        >
          <DownloadSimple className="ic" />
          Baixar .txt
        </button>
      </div>
      <label className="dfa-ck">
        <input type="checkbox" checked={guardei} onChange={(e) => onGuardei(e.target.checked)} data-testid="dfa-guardei" />
        Códigos armazenados em local seguro
      </label>
    </>
  );
}

/** Mensagem de erro por campo `codigo` (ou a mensagem geral) de uma chamada recusada. */
export function mensagemDoCodigo(e: unknown): string {
  const campos = (e as { fields?: Record<string, string> } | null)?.fields;
  return campos?.codigo ?? (msgErroLocal(e, "Não foi possível confirmar o código agora. Tente novamente."));
}
