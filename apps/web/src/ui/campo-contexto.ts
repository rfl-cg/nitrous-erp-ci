// A11Y-19: o `Field` diz aos controles de dentro (`Input`, `Select`, `Textarea`, e quem usa `useAriaDoCampo`) se há erro e qual
// elemento o mostra, para o leitor de tela anunciar «inválido» e ler o erro como descrição (WCAG 3.3.1 e 4.1.2). Só há atributo com erro.
// Fica fora de `ui.tsx` para `ui/EmailInput` e `ui/SenhaInput` servirem também ao console, que não carrega o resto do ERP.
import { createContext, useContext, type AriaAttributes } from "react";

export const CampoContexto = createContext<{ invalido: boolean; idMensagem: string; temMensagem?: boolean; idRotulo?: string } | null>(null);

type AriaProps = { "aria-invalid"?: AriaAttributes["aria-invalid"]; "aria-describedby"?: string };

const somar = (atual: string | undefined, id: string) => (!atual ? id : atual.split(/\s+/).includes(id) ? atual : `${atual} ${id}`);

/** `aria-invalid` e `aria-describedby` do campo: quem está dentro de um `Field` com erro ganha os dois; o que a tela já passa vence (o `describedby` soma). */
export function useAriaDoCampo(props: AriaProps) {
  const campo = useContext(CampoContexto);
  const proprio = props["aria-describedby"];
  if (!campo?.invalido) return { "aria-invalid": props["aria-invalid"], "aria-describedby": proprio };
  return { "aria-invalid": props["aria-invalid"] ?? true, "aria-describedby": somar(proprio, campo.idMensagem) };
}

/**
 * Para o campo que tem botões junto (o olho da senha, a lista de domínios): dentro do `<label>` do `Field`, o texto deles
 * entraria no nome do campo. O nome passa a ser só o título (`aria-labelledby`), e a dica ou o erro viram descrição.
 */
export function useAriaDeCampoComBotao(props: AriaProps & { "aria-label"?: string; "aria-labelledby"?: string }) {
  const campo = useContext(CampoContexto);
  const aria = useAriaDoCampo(props);
  if (!campo?.idRotulo || props["aria-label"] || props["aria-labelledby"]) return aria;
  return {
    ...aria,
    "aria-labelledby": campo.idRotulo,
    "aria-describedby": campo.temMensagem ? somar(aria["aria-describedby"], campo.idMensagem) : aria["aria-describedby"],
  };
}
