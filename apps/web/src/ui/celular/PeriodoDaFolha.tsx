// O período das folhas de filtro do celular (compras, cotações e vendas): os atalhos do computador em pílulas e, em
// «Personalizado», as duas datas. A folha decide o que fazer com o resultado em `digitado()`.
import { useState } from "react";
import { fmtDiaISO, type Periodo } from "../../lib/datas";
import { atalhosDePeriodo } from "../../pages/estoque/comum";
import { Field } from "../ui";
import { Pilulas } from "./Pilulas";

const PERSONALIZADO = "Personalizado";
export const PERIODO_INCOMPLETO = "Informe a data inicial e a data final do período.";

/** `atual`: o período do rascunho. `classe`: prefixo das classes da folha (`<classe>-grupo`, `-rotulo`, `-par`). */
export function usePeriodoDaFolha(atual: Periodo, aoEscolher: (p: Periodo) => void, classe: string) {
  const atalhos = atalhosDePeriodo(true).map((o) => ({ l: o.l, p: o.p() }));
  const doAtalho = atalhos.find((a) => a.p.de === atual.de && a.p.ate === atual.ate)?.l;
  const [personalizado, setPersonalizado] = useState(!doAtalho);
  const [de, setDe] = useState(atual.de);
  const [ate, setAte] = useState(atual.ate);

  return {
    /** `undefined`: vale o rascunho (atalho escolhido); `null`: falta uma das datas. */
    digitado(): Periodo | null | undefined {
      if (!personalizado) return undefined;
      if (!de !== !ate) return null;
      return de ? { de, ate, rotulo: `${fmtDiaISO(de)} a ${fmtDiaISO(ate)}` } : { de: "", ate: "", rotulo: "Todo o período" };
    },
    limpar(p: Periodo) {
      setPersonalizado(false);
      setDe(p.de);
      setAte(p.ate);
    },
    bloco: (
      <div className={`${classe}-grupo`}>
        <span className={`${classe}-rotulo`} aria-hidden="true">Período</span>
        <Pilulas
          rotulo="Período"
          opcoes={[...atalhos.map((a) => ({ valor: a.l, rotulo: a.l })), { valor: PERSONALIZADO, rotulo: PERSONALIZADO }]}
          valor={personalizado ? PERSONALIZADO : (doAtalho ?? null)}
          aoEscolher={(v) => {
            setPersonalizado(v === PERSONALIZADO);
            const p = atalhos.find((a) => a.l === v)?.p;
            if (!p) return;
            aoEscolher(p);
            setDe(p.de);
            setAte(p.ate);
          }}
        />
        {personalizado && (
          <div className={`${classe}-par`}>
            <Field label="De">
              <input type="date" value={de} onChange={(e) => setDe(e.target.value)} aria-label="De" />
            </Field>
            <Field label="Até">
              <input type="date" value={ate} onChange={(e) => setAte(e.target.value)} aria-label="Até" />
            </Field>
          </div>
        )}
      </div>
    ),
  };
}
