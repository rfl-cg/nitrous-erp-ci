// O campo de e-mail do produto (EMAIL-63): o `<input>` de sempre, com os domínios mais usados depois do `@`, o aviso de
// domínio provavelmente errado (nunca troca sozinho) e, com vários endereços separados por `;` ou `,`, completando o último.
// `name`, `id`, `autocomplete` e `type` passam direto. No ERP, `<Input kind="email">` já é este campo; o console e os
// formulários com `<input>` próprio usam este direto, por isso não depende de `ui.tsx`.
import { createContext, lazy, Suspense, useCallback, useContext, useRef, type ComponentProps, type ComponentType, type InputHTMLAttributes, type Ref } from "react";
import { useAriaDeCampoComBotao } from "./campo-contexto";
import type { TeclasDoEmail } from "./EmailSugestoes";
// fica no pedaço de quem tem o campo (menos de 0,5 KB): separada, `Configuracoes` passava do teto só pelos caminhos da pré-carga
import "./ListaSugestoes";
import "./email-input.css";

// sem rede (ou publicação nova no meio), o campo segue funcionando sem a lista
type Props = ComponentProps<typeof import("./EmailSugestoes").default>;
const carregar = (): Promise<{ default: ComponentType<Props> }> => import("./EmailSugestoes").catch(() => ({ default: () => null }));
const EmailSugestoes = lazy(carregar);
// não valida nada: só diz quando vale carregar a lista
const TEM_ARROBA = /@/;

/** E-mail de quem está logado: o domínio dele, quando é o da empresa, entra primeiro na lista. */
export const EmailDaPessoa = createContext<string | undefined>(undefined);

export function EmailInput({ ref, onKeyDown, onFocus, ...props }: InputHTMLAttributes<HTMLInputElement> & { ref?: Ref<HTMLInputElement> }) {
  const campo = useRef<HTMLInputElement | null>(null);
  const teclas = useRef<TeclasDoEmail>(null);
  const aria = useAriaDeCampoComBotao(props);
  const email = useContext(EmailDaPessoa);
  const valor = String(props.value ?? "");
  const juntar = useCallback((el: HTMLInputElement | null) => {
    campo.current = el;
    if (typeof ref === "function") ref(el);
    else if (ref) ref.current = el;
  }, [ref]);
  return (
    <div className="email-campo">
      <input
        inputMode="email"
        autoCapitalize="none"
        autoCorrect="off"
        spellCheck={false}
        aria-autocomplete="list"
        {...props}
        {...aria}
        value={valor}
        ref={juntar}
        onFocus={(e) => (void carregar(), onFocus?.(e))}
        onKeyDown={(e) => (teclas.current?.tecla(e), e.defaultPrevented || onKeyDown?.(e))}
      />
      {TEM_ARROBA.test(valor) && !props.readOnly && !props.disabled && (
        <Suspense fallback={null}>
          <EmailSugestoes ref={teclas} campo={campo} valor={valor} email={email} max={props.maxLength} />
        </Suspense>
      )}
    </div>
  );
}
