import { useCallback, useEffect, useId, useRef, useState, type InputHTMLAttributes, type ReactNode } from "react";
import { ApiError, msgErro } from "../api";
import { Camada } from "../ui";

// Formulário das janelas de planos: motivo obrigatório, um envio por vez e erro do servidor marcado no campo, com o foco nele.

export type Erros = Record<string, string>;

/** Recusa antes de enviar, com o mesmo destaque de campo que a recusa do servidor. */
export class ErroDeCampo extends Error {
  constructor(public campos: Erros) {
    super("Alguns campos precisam de correção.");
  }
}

/** «body.comercial.preco_mensal» → «preco_mensal»: o último nome é o do campo na tela. */
function camposDo(e: unknown): Erros {
  if (e instanceof ErroDeCampo) return e.campos;
  if (!(e instanceof ApiError)) return {};
  const out: Erros = {};
  for (const [local, msg] of Object.entries(e.fields)) out[local.replace(/\[\d+\]$/, "").split(".").pop() as string] ??= msg;
  return out;
}

/** O registro mudou depois que a tela o leu (outra aba, outro aparelho): nada foi gravado. */
export const desatualizado = (e: unknown) => e instanceof ApiError && e.ehProblema("versao_desatualizada");
export const MSG_DESATUALIZADO = "Este registro foi alterado depois de aberto e nada foi gravado. Feche esta janela e abra outra vez para ver os valores atuais.";

/** Leva o foco a um elemento estável depois que a janela fecha e o botão que a abriu deixa de existir. */
export function useFocoDepois() {
  const [alvo, setAlvo] = useState("");
  useEffect(() => {
    if (!alvo) return;
    document.getElementById(alvo)?.focus();
    setAlvo("");
  }, [alvo]);
  return useCallback((id: string) => setAlvo(id), []);
}

const MOTIVO_CURTO = "Informe o motivo, com pelo menos 10 caracteres.";

export function ModalForm({ id, titulo, texto, botao, perigo, larga, pronto = true, aoDesatualizar, children, enviar, fechar }: {
  id: string; titulo: string; texto?: ReactNode; botao: string; perigo?: boolean; larga?: boolean; pronto?: boolean;
  aoDesatualizar?: () => void; children?: (erros: Erros) => ReactNode; enviar: (motivo: string) => Promise<void>; fechar: () => void;
}) {
  const [motivo, setMotivo] = useState("");
  const [campos, setCampos] = useState<Erros>({});
  const [geral, setGeral] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const emCurso = useRef(false);
  const corpo = useRef<HTMLFormElement>(null);
  useEffect(() => {
    if (Object.keys(campos).length === 0) return;
    const alvo = corpo.current?.querySelector<HTMLElement>('[aria-invalid="true"]');
    alvo?.focus();
    alvo?.scrollIntoView({ block: "center" });
  }, [campos]);

  async function confirmar() {
    if (emCurso.current) return;
    setGeral("");
    if (motivo.trim().length < 10) {
      setCampos({ motivo: MOTIVO_CURTO });
      return;
    }
    setCampos({});
    emCurso.current = true;
    setOcupado(true);
    try {
      await enviar(motivo.trim());
    } catch (e) {
      if (desatualizado(e)) {
        aoDesatualizar?.();
        setGeral(MSG_DESATUALIZADO);
        return;
      }
      const c = camposDo(e);
      setCampos(c);
      // campo que a janela não mostra não pode sumir em silêncio
      const visiveis = Object.keys(c).filter((n) => corpo.current?.querySelector(`[name="${n}"]`));
      if (visiveis.length === 0 || visiveis.length < Object.keys(c).length) setGeral(msgErro(e, e instanceof ErroDeCampo ? e.message : "Não foi possível concluir."));
    } finally {
      emCurso.current = false;
      setOcupado(false);
    }
  }

  return (
    <Camada aberta tipo="modal" fechar={fechar} rotuloId={id} larga={larga}>
      <form ref={corpo} noValidate onSubmit={(e) => { e.preventDefault(); void confirmar(); }}>
        <h2 id={id}>{titulo}</h2>
        {texto ? <p>{texto}</p> : null}
        <div className="pl-form">
          {children?.(campos)}
          <Campo nome="motivo" rotulo="Motivo (obrigatório, mín. 10 caracteres)" erros={campos} inteiro>
            {(p) => <textarea className="ta" maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} {...p} />}
          </Campo>
        </div>
        <div className="hint">A ação é registrada na auditoria.</div>
        {geral ? <div className="form-err" role="alert">{geral}</div> : null}
        <div className="foot">
          <button type="button" className="btn" onClick={fechar}>Cancelar</button>
          <button type="submit" className={`btn ${perigo ? "danger" : "primary"}`} aria-busy={ocupado} disabled={ocupado || !pronto}>{botao}</button>
        </div>
      </form>
    </Camada>
  );
}

type Ligacao = { id: string; name: string; "aria-invalid"?: true; "aria-describedby"?: string };

export function Campo({ nome, rotulo, erros, dica, inteiro, children }: { nome: string; rotulo: string; erros: Erros; dica?: string; inteiro?: boolean; children: (p: Ligacao) => ReactNode }) {
  const id = useId();
  const erro = erros[nome];
  return (
    <div className={`field${inteiro ? " pl-cheio" : ""}`}>
      <label htmlFor={id}>{rotulo}</label>
      {children({ id, name: nome, ...(erro ? { "aria-invalid": true as const, "aria-describedby": `${id}-e` } : dica ? { "aria-describedby": `${id}-d` } : {}) })}
      {erro ? <span className="form-err" id={`${id}-e`}>{erro}</span> : dica ? <span className="hint" id={`${id}-d`}>{dica}</span> : null}
    </div>
  );
}

export function Texto({ nome, rotulo, erros, dica, inteiro, valor, mudar, ...resto }: {
  nome: string; rotulo: string; erros: Erros; dica?: string; inteiro?: boolean; valor: string; mudar: (v: string) => void;
} & Omit<InputHTMLAttributes<HTMLInputElement>, "value" | "onChange">) {
  return (
    <Campo nome={nome} rotulo={rotulo} erros={erros} dica={dica} inteiro={inteiro}>
      {(p) => <input className="in" value={valor} onChange={(e) => mudar(e.target.value)} autoComplete="off" {...resto} {...p} />}
    </Campo>
  );
}

export function Marca({ marcado, mudar, children, ...resto }: { marcado: boolean; mudar: (v: boolean) => void; children: ReactNode } & Omit<InputHTMLAttributes<HTMLInputElement>, "onChange">) {
  return (
    <label className="pl-marca">
      <input type="checkbox" checked={marcado} onChange={(e) => mudar(e.target.checked)} {...resto} />
      <span>{children}</span>
    </label>
  );
}
