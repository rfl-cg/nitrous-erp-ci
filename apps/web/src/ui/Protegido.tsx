import type { Schemas } from "@nitrous/api-client";
import { useState, type ReactNode } from "react";
import { msgErroSimples } from "../lib/erro";
import { api } from "../lib/session";
import { Field, Input, useToast } from "./ui";
import "./Protegido.css";

// Campos sensíveis na tela (PERM-17, permissoes-v2.md §13): o servidor manda o valor já mascarado (com «•») ou vazio e diz, por classe,
// o que veio oculto (`campos_ocultos`) e o que pode ser mostrado (`campos_revelaveis`). A tela nunca tem o valor inteiro sem pedir.

export type Restricoes = { campos_ocultos?: string[] | null; campos_revelaveis?: string[] | null };
export type Classe = "custo" | "comissao" | "pessoal" | "contato" | "credito" | "bancario" | "funcionario";
type Alvo = { recurso: Schemas["RevelarInput"]["recurso"]; id: string; campo: string };

export const OCULTO = "Oculto para o seu acesso";
/** custo-58: nos pedidos de aprovação o valor existe, mas não é mostrado a quem não vê o custo. */
export const VALOR_OCULTO = "Valor oculto para o seu acesso";
export const mascarado = (v: unknown): v is string => typeof v === "string" && v.includes("•");
export const oculto = (r: Restricoes | undefined, classe: Classe) => !!r?.campos_ocultos?.includes(classe);
export const restrito = (r: Restricoes | undefined) => !!r?.campos_ocultos?.length || !!r?.campos_revelaveis?.length;

/** O valor como a pessoa pode vê-lo, com «Mostrar» quando o modo dela é «revelar» (o acesso fica no histórico do cadastro). */
export function ValorProtegido({ alvo, classe, valor, restricoes, formatar, vazio = "—" }: { alvo: Alvo; classe: Classe; valor?: string | null; restricoes?: Restricoes; formatar?: (v: string) => ReactNode; vazio?: ReactNode }) {
  const toast = useToast();
  const [revelado, setRevelado] = useState<{ de: string; valor: string } | null>(null);
  const [pedindo, setPedindo] = useState(false);
  if (oculto(restricoes, classe)) return <span className="muted">{OCULTO}</span>;
  if (!valor) return <>{vazio}</>;
  if (!mascarado(valor)) return <>{formatar ? formatar(valor) : valor}</>;
  // a revelação vale só para o mesmo cadastro, campo e máscara
  const chave = `${alvo.id}|${alvo.campo}|${valor}`;
  const aberto = revelado?.de === chave ? revelado.valor : null;
  const mostrar = async () => {
    setPedindo(true);
    try {
      const r = await api.call(api.client.POST("/acesso/revelar", { body: alvo }));
      setRevelado({ de: chave, valor: r.valor });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível exibir o dado agora."), "erro");
    } finally {
      setPedindo(false);
    }
  };
  return (
    <span className="protegido">
      <span data-testid={`valor-${alvo.campo}`}>{aberto === null ? valor : formatar ? formatar(aberto) : aberto}</span>
      {aberto === null && restricoes?.campos_revelaveis?.includes(classe) && (
        <button className="btn ghost sm" type="button" onClick={mostrar} disabled={pedindo} aria-label={`Mostrar ${alvo.campo}`} data-testid={`mostrar-${alvo.campo}`}>
          Mostrar
        </button>
      )}
    </span>
  );
}

/**
 * Envolve um campo de formulário: oculto aparece desligado; mascarado aparece só para leitura, com «Mostrar» e «Alterar» (que limpa o
 * campo para digitar um valor novo; deixado em branco, o servidor mantém o atual). Sem restrição, devolve o próprio campo.
 */
export function CampoProtegido({ rotulo, span, alvo, classe, valor, restricoes, aoAlterar, formatar, children }: {
  rotulo: string;
  span?: 2 | 4;
  alvo?: Alvo;
  classe: Classe;
  valor?: string | null;
  restricoes?: Restricoes;
  aoAlterar: () => void;
  formatar?: (v: string) => ReactNode;
  children: ReactNode;
}) {
  if (!alvo) return <>{children}</>; // cadastro novo (ou linha nova): não há o que proteger
  if (oculto(restricoes, classe))
    return (
      <Field label={rotulo} span={span}>
        <Input value="" placeholder={OCULTO} disabled readOnly data-testid={`oculto-${alvo.campo}`} />
      </Field>
    );
  if (!mascarado(valor)) return <>{children}</>;
  return (
    <Field como="grupo" label={rotulo} span={span}>
      <LinhaProtegida alvo={alvo} classe={classe} valor={valor} restricoes={restricoes} aoAlterar={aoAlterar} formatar={formatar} rotulo={rotulo} />
    </Field>
  );
}

/** A linha «valor · Mostrar · Alterar» (usada também fora de um `Field`, como nos contatos). */
export function LinhaProtegida({ rotulo, aoAlterar, ...p }: { rotulo: string; aoAlterar: () => void; alvo: Alvo; classe: Classe; valor?: string | null; restricoes?: Restricoes; formatar?: (v: string) => ReactNode }) {
  return (
    <div className="protegido protegido-campo">
      <ValorProtegido {...p} />
      <button className="btn ghost sm" type="button" onClick={aoAlterar} aria-label={`Alterar ${rotulo}`} data-testid={`alterar-${p.alvo.campo}`}>
        Alterar
      </button>
    </div>
  );
}
