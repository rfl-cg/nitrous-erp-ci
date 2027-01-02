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

/** A única janela de formulário do console (CON-69B): «ModalMotivo» é esta mesma com `deMotivo`. */
export function ModalForm({ id, titulo, texto, botao, perigo, larga, pronto = true, aoDesatualizar, children, depois, enviar, fechar, deMotivo, motivoNoEnvio, semEnter, valido = true, aoInvalidar, falha = "Não foi possível concluir.", semMotivo, aviso = "A ação é registrada na auditoria." }: {
  id: string; titulo: string; texto?: ReactNode; botao: string; perigo?: boolean; larga?: boolean; pronto?: boolean;
  aoDesatualizar?: () => void; children?: (erros: Erros) => ReactNode; enviar: (motivo: string) => Promise<void>; fechar: () => void;
  /** Campos depois do motivo. */
  depois?: (erros: Erros) => ReactNode;
  /** Confirmação com motivo: o foco começa no motivo e quem chama marca os próprios campos; a recusa do servidor vai para o rodapé. */
  deMotivo?: boolean;
  /** Quem chama confere o motivo junto com os demais campos. */
  motivoNoEnvio?: boolean;
  /** Enter num campo não envia. */
  semEnter?: boolean;
  /** Campo de quem chama inválido: nada é enviado e `aoInvalidar` mostra o erro. */
  valido?: boolean; aoInvalidar?: () => void;
  falha?: string;
  /** O formulário não pede motivo: o que a pessoa preenche já é o registro (ex.: contato com a empresa). */
  semMotivo?: boolean;
  /** Frase acima dos botões. */
  aviso?: string;
}) {
  const [motivo, setMotivo] = useState("");
  const [campos, setCampos] = useState<Erros>({});
  const [geral, setGeral] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const [tentou, setTentou] = useState(false);
  const emCurso = useRef(false);
  const corpo = useRef<HTMLFormElement>(null);
  // o foco só vai ao campo inválido depois de um envio recusado: apagar o erro do campo em digitação não pode mover o foco
  const focarErro = useRef(false);
  useEffect(() => {
    if (!focarErro.current || Object.keys(campos).length === 0) return;
    focarErro.current = false;
    const alvo = corpo.current?.querySelector<HTMLElement>('[aria-invalid="true"]');
    alvo?.focus();
    alvo?.scrollIntoView({ block: "center" });
  }, [campos]);

  async function confirmar() {
    if (emCurso.current) return;
    setGeral("");
    setTentou(true);
    if (!valido) aoInvalidar?.();
    if (!semMotivo && !motivoNoEnvio && motivo.trim().length < 10) {
      // com um campo de quem chama inválido, o foco já está nele
      focarErro.current = valido;
      setCampos({ motivo: MOTIVO_CURTO });
      return;
    }
    setCampos({});
    if (!valido) return;
    emCurso.current = true;
    setOcupado(true);
    try {
      await enviar(motivo.trim());
    } catch (e) {
      if (deMotivo) {
        setGeral(msgErro(e, falha));
        return;
      }
      if (desatualizado(e)) {
        aoDesatualizar?.();
        setGeral(MSG_DESATUALIZADO);
        return;
      }
      const c = camposDo(e);
      focarErro.current = true;
      setCampos(c);
      // campo que a janela não mostra não pode sumir em silêncio
      const visiveis = Object.keys(c).filter((n) => corpo.current?.querySelector(`[name="${n}"]`));
      if (visiveis.length === 0 || visiveis.length < Object.keys(c).length) setGeral(msgErro(e, e instanceof ErroDeCampo ? e.message : falha));
    } finally {
      emCurso.current = false;
      setOcupado(false);
    }
  }

  return (
    <Camada aberta guardar tipo="modal" fechar={fechar} rotuloId={id} larga={larga}>
      <form ref={corpo} noValidate onSubmit={(e) => { e.preventDefault(); if (!semEnter) void confirmar(); }}
        // o campo alterado perde o próprio erro
        onChange={(e) => {
          const nome = (e.target as Element).getAttribute("name") ?? "";
          if (campos[nome]) setCampos(({ [nome]: _, ...resto }) => resto);
        }}>
        <h2 id={id}>{titulo}</h2>
        {texto ? <p>{texto}</p> : null}
        <div className="pl-form">
          {children?.(campos)}
          {semMotivo ? null : (
            <Campo nome="motivo" rotulo="Motivo (obrigatório, mín. 10 caracteres)" erros={campos} inteiro>
              {(p) => <textarea className="ta" data-foco={deMotivo ? true : undefined} maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} {...p} />}
            </Campo>
          )}
          {depois?.(campos)}
        </div>
        <div className="hint" style={tentou && !valido ? { color: "var(--danger)" } : undefined}>{tentou && !valido ? "Confira os campos acima." : aviso}</div>
        {geral ? <div className="form-err" role="alert">{geral}</div> : null}
        <div className="foot">
          <button type="button" className="btn" data-cancelar onClick={fechar}>Cancelar</button>
          <button type={semEnter ? "button" : "submit"} onClick={semEnter ? () => void confirmar() : undefined} className={`btn ${perigo ? "danger" : "primary"}`} aria-busy={ocupado} disabled={ocupado || !pronto}>{botao}</button>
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
