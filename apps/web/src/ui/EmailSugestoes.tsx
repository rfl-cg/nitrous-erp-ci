// A parte do campo de e-mail que só carrega quando há um `@`: a lista de domínios e o aviso de domínio provavelmente errado.
// Fica fora do pedaço inicial (orçamento de 170 KB): o login só paga o campo.
import { useEffect, useId, useImperativeHandle, useState, type KeyboardEvent, type Ref, type RefObject } from "react";
import { useDebouncedValor } from "../lib/debounce";
import { completarDominio, correcaoDeEmail, dominioProprio, sugestoesDeDominio } from "../lib/email-dominios";
import { ListaSugestoes, setaDaLista } from "./ListaSugestoes";

export type TeclasDoEmail = { tecla: (e: KeyboardEvent<HTMLInputElement>) => void };

/** Escreve no campo como a pessoa escreveria: o `onChange` da tela recebe o evento de sempre. */
function escrever(el: HTMLInputElement, valor: string) {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(el, valor);
  el.dispatchEvent(new Event("input", { bubbles: true }));
}

export default function EmailSugestoes({ campo, valor, email, max, ref }: { campo: RefObject<HTMLInputElement | null>; valor: string; email?: string; max?: number; ref?: Ref<TeclasDoEmail> }) {
  const id = useId();
  const empresa = dominioProprio(email);
  // só abre com a pessoa no campo: o preenchimento automático e o valor já salvo não abrem lista
  const [aberto, setAberto] = useState(() => document.activeElement === campo.current);
  const [escolha, setEscolha] = useState<{ valor: string; i: number } | null>(null);
  // o aviso do endereço ainda pela metade espera a pausa da digitação (e nunca a saída do campo, que moveria o botão de enviar)
  const parado = useDebouncedValor(valor, 700);
  useEffect(() => {
    const el = campo.current;
    if (!el) return;
    let saida: ReturnType<typeof setTimeout> | undefined;
    const ficar = () => clearTimeout(saida);
    const abrir = () => { ficar(); setAberto(document.activeElement === el); };
    // a espera deixa o clique logo abaixo de uma lista no fluxo (numa janela) chegar ao destino antes de o conteúdo subir
    const fechar = () => { saida = setTimeout(() => setAberto(false), 150); };
    el.addEventListener("input", abrir);
    el.addEventListener("focus", ficar);
    el.addEventListener("blur", fechar);
    return () => {
      ficar();
      el.removeEventListener("input", abrir);
      el.removeEventListener("focus", ficar);
      el.removeEventListener("blur", fechar);
    };
  }, [campo]);

  const itens = aberto ? sugestoesDeDominio(valor, empresa, max) : [];
  // nada vem destacado: só as setas destacam, e sem destaque o Enter e o Tab (o «próximo» do teclado) seguem como sempre
  const ativo = itens.length && escolha?.valor === valor ? Math.min(escolha.i, itens.length - 1) : -1;
  const correcao = correcaoDeEmail(valor, empresa, max);
  const avisar = correcao && (!correcao.escrevendo || parado === valor);
  const escolher = (dominio: string) => {
    escrever(campo.current!, completarDominio(valor, dominio));
    setAberto(false);
  };

  useImperativeHandle(ref, () => ({
    tecla: (e) => {
      if (!itens.length) return;
      const seta = setaDaLista(e, ativo, itens.length);
      if (seta !== null) return setEscolha({ valor, i: seta });
      if (e.key === "Enter" && ativo >= 0) {
        e.preventDefault();
        escolher(itens[ativo]);
      }
    },
  }));

  const mostrar = itens.length > 0;
  useEffect(() => {
    const el = campo.current;
    if (!el || !mostrar) return;
    el.setAttribute("aria-controls", id);
    if (ativo >= 0) el.setAttribute("aria-activedescendant", `${id}-${ativo}`);
    return () => {
      el.removeAttribute("aria-controls");
      el.removeAttribute("aria-activedescendant");
    };
  }, [campo, mostrar, ativo, id]);

  return (
    <>
      {mostrar && (
        <div className="email-ancora">
          <ListaSugestoes id={id} rotulo="Domínios sugeridos" itens={itens} ativo={ativo} onEscolher={escolher} onFechar={() => setAberto(false)} foraDoTab render={(d) => `@${d}`} />
        </div>
      )}
      <div aria-live="polite">
        {avisar && (
          <div className="email-dica" data-testid="email-dica">
            <span>Domínio sugerido: {correcao.dominio}</span>
            <button type="button" onMouseDown={(e) => e.preventDefault()} onClick={(e) => {
              // pelo teclado o foco está no botão, que some com o aviso: volta para o campo. No toque o foco fica onde está.
              if (document.activeElement === e.currentTarget) campo.current!.focus();
              escrever(campo.current!, correcao.valor);
            }}>
              Usar {correcao.dominio}
            </button>
          </div>
        )}
      </div>
    </>
  );
}
