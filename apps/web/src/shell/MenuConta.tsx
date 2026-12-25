import { Buildings, ChatCenteredDots, Sparkle, DeviceMobile, Keyboard, Laptop, LockKey, Moon, ShieldCheck, SignOut, Sun } from "@phosphor-icons/react";
import { gereGrupoEconomico } from "../lib/session";
import { usePreferenciaUI } from "../lib/preferencias-ui";
import { TAMANHOS, type Tamanho } from "../lib/tamanho-tela";

// O conteúdo do menu da conta é um chunk à parte (A-01: abriu espaço no JS inicial para o Tamanho da tela); a casca o baixa assim que monta.
type Prefs = { theme?: string; density?: string };
type Props = {
  me?: { nome?: string; email?: string; duas_etapas?: boolean; permissoes?: string[] | null };
  prefs: Prefs;
  setPrefs: (f: (p: Prefs) => Prefs) => void;
  tam: { efetivo: Tamanho; definir: (t: Tamanho) => void; cabe: (t: Tamanho) => boolean };
  toast: (msg: string) => void;
  toque: boolean;
  reportar?: () => void;
  fechar: () => void;
  onSenha: () => void;
  onDuasEtapas: () => void;
  onSessoes: () => void;
  onCelular: () => void;
  /** «IA» (PERM-39/40): só para quem tem ia.usar */
  onIA?: () => void;
  onGrupo: () => void;
  onSair: () => void;
};

export default function MenuConta({ me, prefs, setPrefs, tam, toast, toque, reportar, fechar, onSenha, onDuasEtapas, onSessoes, onCelular, onIA, onGrupo, onSair }: Props) {
  const [avisoNotif, definirAvisoNotif] = usePreferenciaUI("aviso_notificacao", { ativo: true });
  return (
    <div style={{ minWidth: 260 }}>
      <div className="row" style={{ justifyContent: "flex-start" }}>
        <div>
          {me?.nome}
          <small style={{ display: "block", color: "var(--text-3)", fontSize: "var(--fs-s)" }}>{me?.email}</small>
        </div>
      </div>
      <div className="sep" />
      <div className="row">
        Tema
        <span className="seg">
          <button aria-pressed={prefs.theme !== "dark"} aria-label="Tema claro" title="Tema claro" onClick={() => setPrefs((p) => ({ ...p, theme: "light" }))}>
            <Sun className="ic" style={{ width: 14, height: 14 }} />
          </button>
          <button aria-pressed={prefs.theme === "dark"} aria-label="Tema escuro" title="Tema escuro" onClick={() => setPrefs((p) => ({ ...p, theme: "dark" }))}>
            <Moon className="ic" style={{ width: 14, height: 14 }} />
          </button>
        </span>
      </div>
      <div className="row">
        Densidade
        <span className="seg">
          <button aria-pressed={prefs.density !== "compact"} onClick={() => setPrefs((p) => ({ ...p, density: "comfortable" }))}>
            Confortável
          </button>
          <button aria-pressed={prefs.density === "compact"} onClick={() => setPrefs((p) => ({ ...p, density: "compact" }))}>
            Compacta
          </button>
        </span>
      </div>
      <div className="row">
        <label htmlFor="tamanho-tela">Tamanho da tela</label>
        <select id="tamanho-tela" className="tamanho-sel" data-testid="tamanho-tela" aria-keyshortcuts="Alt+Equal Alt+Minus Alt+0" value={tam.efetivo} onChange={(e) => tam.definir(Number(e.target.value) as Tamanho)}>
          {TAMANHOS.map((t) => <option key={t} value={t} disabled={!tam.cabe(t)}>{t}%{t === 100 ? " (padrão)" : ""}</option>)}
        </select>
      </div>
      <div className="row">
        <label htmlFor="aviso-notificacao">Mostrar aviso quando chegar notificação</label>
        <input id="aviso-notificacao" type="checkbox" data-testid="aviso-notificacao" checked={avisoNotif.ativo !== false} onChange={(e) => definirAvisoNotif({ ativo: e.target.checked })} />
      </div>
      <div className="sep" />
      <button className="it keyboard-help" onClick={() => toast("Ctrl+K busca · N novo cadastro · / filtra a lista · Alt + / Alt − / Alt 0 tamanho da tela · Esc fecha painéis")}>
        <Keyboard className="ic" />
        Atalhos de teclado
      </button>
      {!toque && reportar && <button className="it" onClick={() => (fechar(), reportar())}>
        <ChatCenteredDots className="ic" />
        Reportar problema
      </button>}
      <button className="it" onClick={() => (fechar(), onSenha())} data-testid="trocar-senha">
        <LockKey className="ic" />
        Trocar senha
      </button>
      <button className="it" onClick={() => (fechar(), onDuasEtapas())} data-testid="duas-etapas">
        <ShieldCheck className="ic" />
        Verificação em duas etapas
        <span className={`dfa-pill ${me?.duas_etapas ? "ok" : ""}`}>{me?.duas_etapas ? "Ligada" : "Desligada"}</span>
      </button>
      <button className="it" onClick={() => (fechar(), onSessoes())} data-testid="aparelhos-sessoes">
        <Laptop className="ic" />
        Aparelhos e sessões
      </button>
      <button className="it" onClick={() => (fechar(), onCelular())} data-testid="celular">
        <DeviceMobile className="ic" />
        Celular e códigos
      </button>
      {onIA && (
        <button className="it" onClick={() => (fechar(), onIA())} data-testid="minha-ia-abrir">
          <Sparkle className="ic" />
          IA: uso e histórico
        </button>
      )}
      {gereGrupoEconomico(me) && (
        <button className="it" onClick={() => (fechar(), onGrupo())} data-testid="grupo-economico-abrir">
          <Buildings className="ic" />
          Grupo econômico
        </button>
      )}
      <button className="it" onClick={onSair} data-testid="sair">
        <SignOut className="ic" />
        Sair
      </button>
    </div>
  );
}
