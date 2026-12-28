// O campo de senha do produto (SENHA-63): o `<input>` de sempre com o botão de mostrar e ocultar dentro dele. Todo campo em que
// uma pessoa digita senha usa este. Ficam de fora o código de gerente (digitado no balcão, na frente do cliente) e as chaves
// de integração. `name`, `id` e `autocomplete` passam direto, para o gerenciador de senhas e o preenchimento automático.
// Serve ao ERP e ao console do dono; por isso não depende de `ui.tsx`.
import { Eye, EyeSlash } from "@phosphor-icons/react";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type InputHTMLAttributes, type Ref } from "react";
import { useAriaDeCampoComBotao } from "./campo-contexto";
import "./senha-input.css";

export function SenhaInput({ ref, ...props }: Omit<InputHTMLAttributes<HTMLInputElement>, "type"> & { ref?: Ref<HTMLInputElement> }) {
  const [visivel, setVisivel] = useState(false);
  const campo = useRef<HTMLInputElement | null>(null);
  const cursor = useRef<[number, number] | null>(null);
  const aria = useAriaDeCampoComBotao(props);
  const juntar = useCallback((el: HTMLInputElement | null) => {
    campo.current = el;
    if (typeof ref === "function") ref(el);
    else if (ref) ref.current = el;
  }, [ref]);

  // Volta a esconder ao enviar o formulário (o `type` já no mesmo instante, para o navegador guardar a senha como senha).
  useEffect(() => {
    const form = campo.current?.form;
    if (!form) return;
    const esconder = () => {
      campo.current!.type = "password";
      setVisivel(false);
    };
    form.addEventListener("submit", esconder);
    return () => form.removeEventListener("submit", esconder);
  }, []);
  // Usada a senha, volta a esconder: Enter ou Ctrl+S, e qualquer botão que não seja um olho (rodapé de janela, «Testar»).
  useEffect(() => {
    if (!visivel) return;
    const usar = (e: Event) => {
      const alvo = e.target as Element;
      const usou = e instanceof KeyboardEvent
        ? (e.key === "Enter" && alvo instanceof HTMLInputElement) || ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s")
        : !!alvo.closest("button:not(.senha-olho)");
      if (!usou) return;
      campo.current!.type = "password";
      setVisivel(false);
    };
    document.addEventListener("click", usar, true);
    document.addEventListener("keydown", usar, true);
    return () => {
      document.removeEventListener("click", usar, true);
      document.removeEventListener("keydown", usar, true);
    };
  }, [visivel]);
  // Sem formulário: o envio trava o campo ou a tela o esvazia depois de salvar (apagar digitando, com o foco nele, não conta).
  const travado = !!(props.disabled || props.readOnly);
  const vazio = !props.value;
  useEffect(() => {
    if (travado || (vazio && document.activeElement !== campo.current)) setVisivel(false);
  }, [travado, vazio]);
  // Trocar o `type` pode jogar o cursor para o fim: volta para onde estava.
  useLayoutEffect(() => {
    if (cursor.current) campo.current?.setSelectionRange(...cursor.current);
    cursor.current = null;
  }, [visivel]);

  const alternar = () => {
    const el = campo.current!;
    if (document.activeElement === el) cursor.current = [el.selectionStart ?? el.value.length, el.selectionEnd ?? el.value.length];
    setVisivel((v) => !v);
  };
  const nome = visivel ? "Ocultar senha" : "Mostrar senha";
  return (
    <div className="senha-campo">
      <input {...props} {...aria} ref={juntar} type={visivel ? "text" : "password"} autoCapitalize="none" autoCorrect="off" spellCheck={false} />
      {/* O nome vem do texto escondido, não de `aria-label`: assim «Senha» continua apontando só para o campo.
          `mousedown` cancelado: o foco (e o teclado do celular) fica no campo. */}
      <button type="button" className="senha-olho" title={nome} onMouseDown={(e) => e.preventDefault()} onClick={alternar}>
        {visivel ? <EyeSlash aria-hidden="true" /> : <Eye aria-hidden="true" />}
        <span className="senha-nome">{nome}</span>
      </button>
    </div>
  );
}
