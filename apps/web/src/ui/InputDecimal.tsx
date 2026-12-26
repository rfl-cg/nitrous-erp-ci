import { useState, type InputHTMLAttributes } from "react";
import { parseNum, virgula } from "../lib/numeros";
import { Input } from "./ui";

// UX-34: campo de número com casas decimais (medidas em mm, tamanho de fonte) cujo estado é um número, mas que guarda o
// TEXTO enquanto a pessoa digita: «2,» não vira «2» no meio da digitação.
// Sem type="number" (roda do mouse, teclado do celular): é `Input kind="decimal"`. Aceita vírgula ou ponto, como `parseNum`.
// O pai recebe `null` com o campo vazio e decide o valor (`n ?? 0`, `n || undefined`); nada é ajustado a limite algum.
// Atenção: se o pai troca `null` por 0 (`n ?? 0` e `value` com `|| 0`), o campo volta a mostrar «0» ao apagar tudo; só mostra vazio quem passa `null`/`undefined` de volta (campo opcional).
// Mora fora de ui/ui.tsx porque lib/numeros.ts não entra no JS inicial (veja o comentário de InputInteiro).
type Props = Omit<InputHTMLAttributes<HTMLInputElement>, "value" | "onChange" | "type" | "inputMode"> & {
  value: number | null | undefined;
  onChange: (n: number | null) => void;
};
const lido = (t: string) => {
  const n = parseNum(t);
  return Number.isFinite(n) ? n : null;
};
export function InputDecimal({ value, onChange, ...props }: Props) {
  const atual = value ?? null;
  const [texto, setTexto] = useState(atual === null ? "" : virgula(String(atual)));
  // O valor mudou por fora (arrastar o campo na etiqueta, outro padrão): o texto acompanha. Ajuste no próprio render.
  const [visto, setVisto] = useState(atual);
  if (atual !== visto) {
    setVisto(atual);
    if (atual !== lido(texto)) setTexto(atual === null ? "" : virgula(String(atual)));
  }
  return (
    <Input
      {...props}
      kind="decimal"
      data-decimal=""
      value={texto}
      onChange={(e) => {
        // Só o que um número digitado pode ter: dígitos, «-», vírgula e ponto (colar «R$ 2,5» ou letras não entra).
        const t = e.target.value.replace(/[^\d.,-]/g, "");
        setTexto(t);
        const n = lido(t);
        if (n !== atual) onChange(n);
      }}
    />
  );
}
