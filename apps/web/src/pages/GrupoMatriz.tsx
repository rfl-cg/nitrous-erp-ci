import type { Schemas } from "@nitrous/api-client";
import { useMemo, useState } from "react";
import { bloquear, inclui, liberar, temEfeito } from "../lib/permissoes";
import { Field, Input, Select } from "../ui/ui";
import "./GrupoAlcance.css"; // o segmentado `.alc` é o mesmo da coluna «Alcance»
import "./GrupoMatriz.css";

// Tipo do grupo e matriz tri-estado de ações (PERM-22, docs/modulos/permissoes-v2.md §5 e §24; design/permissoes-v2-preview.html, aprovado em
// 02/12): cada ação do catálogo fica em «Concede» (✓), «Nega» (⊘) ou «Herda» (·). O tipo de grupo só vale nos módulos em modo «ativo»; com a
// empresa em compat o grupo segue sendo a lista de permissões de sempre (regra 11), e a lista de caixas do editor continua igual.

export type EstadoAcao = "herda" | "concede" | "nega";
export type TipoGrupo = "papel" | "complemento" | "restricao";

export const ROTULO_TIPO: Record<TipoGrupo, string> = { papel: "Papel", complemento: "Complemento", restricao: "Restrição" };
const TEXTO_TIPO: Record<TipoGrupo, string> = {
  papel: "Cargo da pessoa: é o grupo principal e concede as permissões do cargo.",
  complemento: "Soma permissões extras ao papel de quem o recebe. Pode negar ações.",
  restricao: "Apenas nega: remove ações de quem o recebe, mesmo que outro grupo as conceda.",
};

type Opcao<T extends string> = { v: T; t: string; dica: string };

/** Segmentado de poucas opções (mesmo visual de «Alcance»): usado pela matriz e pelos ajustes por pessoa. */
export function Segmentado<T extends string>({ rotulo, valor, opcoes, aoEscolher, testid, desativado }: { rotulo: string; valor: T; opcoes: Opcao<T>[]; aoEscolher: (v: T) => void; testid: string; desativado?: boolean }) {
  return (
    <div className="alc tri" role="group" aria-label={rotulo} data-testid={testid}>
      {opcoes.map((o) => (
        <button key={o.v} type="button" aria-pressed={valor === o.v} disabled={desativado} title={o.dica} className={`tri-${o.v}`} data-testid={`${testid}-${o.v}`} onClick={() => aoEscolher(o.v)}>
          {o.t}
        </button>
      ))}
    </div>
  );
}

const OPCOES_ACAO: Opcao<EstadoAcao>[] = [
  { v: "herda", t: "· Herda", dica: "Não decide: segue os demais grupos" },
  { v: "concede", t: "✓ Concede", dica: "Concede a ação" },
  { v: "nega", t: "⊘ Nega", dica: "Nega a ação, mesmo que outro grupo a conceda" },
];

export const estadoDaAcao = (permissoes: string[], negadas: string[], chave: string): EstadoAcao => (negadas.includes(chave) ? "nega" : inclui(permissoes, chave) ? "concede" : "herda");

type Modulo = Schemas["ModuloPermissoes"];

/** Aplica o estado escolhido à ação: uma chave nunca fica ao mesmo tempo em «permissões» e em «negadas». */
export function aplicarEstado(g: { permissoes: string[]; negadas?: string[] }, chave: string, estado: EstadoAcao, catalogo: string[]) {
  const negadas = (g.negadas ?? []).filter((c) => c !== chave);
  if (estado === "concede") return { permissoes: liberar(g.permissoes, [chave]), negadas };
  const permissoes = estado === "nega" || inclui(g.permissoes, chave) ? bloquear(g.permissoes, [chave], catalogo).permissoes : g.permissoes;
  return { permissoes, negadas: estado === "nega" ? [...negadas, chave].sort() : negadas };
}

type Props = {
  tipo: TipoGrupo;
  descricao: string;
  permissoes: string[];
  negadas: string[];
  modulos: Modulo[];
  pode: (chave: string) => boolean;
  aoMudar: (parcial: { tipo?: TipoGrupo; descricao?: string; permissoes?: string[]; negadas?: string[] }) => void;
};

/** Seções «Tipo do grupo» e «Matriz de ações» do editor de grupos. */
export function TipoEMatriz({ tipo, descricao, permissoes, negadas, modulos, pode, aoMudar }: Props) {
  const [busca, setBusca] = useState("");
  const catalogo = useMemo(() => modulos.flatMap((m) => m.itens.map((p) => p.chave)), [modulos]);
  const soNega = tipo === "restricao";
  const opcoes = soNega ? OPCOES_ACAO.filter((o) => o.v !== "concede") : OPCOES_ACAO;
  const filtro = busca.trim().toLowerCase();
  return (
    <>
      <section className="grupo-tipo" aria-label="Tipo do grupo" data-testid="grupo-tipo">
        <h3>Tipo do grupo</h3>
        <Field label="Tipo" hint={TEXTO_TIPO[tipo]}>
          <Select
            data-testid="grupo-tipo-select"
            value={tipo}
            onChange={(e) => {
              const novo = e.target.value as TipoGrupo;
              aoMudar(novo === "restricao" ? { tipo: novo, permissoes: [] } : { tipo: novo });
            }}
            options={(Object.keys(ROTULO_TIPO) as TipoGrupo[]).map((t) => ({ value: t, label: ROTULO_TIPO[t] }))}
          />
        </Field>
        <Field label="Descrição (opcional)">
          <Input value={descricao} maxLength={300} onChange={(e) => aoMudar({ descricao: e.target.value })} placeholder="Para que serve este grupo" />
        </Field>
        <p className="muted">Complemento e restrição aplicam-se apenas aos módulos em que a empresa ativou o novo controle (modo ativo). Nos demais, aplica-se o grupo principal da pessoa.</p>
      </section>
      <section className="grupo-matriz" aria-label="Matriz de ações" data-testid="grupo-matriz">
        <h3>Matriz de ações</h3>
        <p className="muted">
          <b>✓ Concede</b> concede a ação. <b>⊘ Nega</b> a remove de quem está no grupo e prevalece sobre a concessão de qualquer outro grupo (apenas um ajuste individual «Ativa» a supera, e nunca no caso de restrição). <b>· Herda</b> não decide.
          {soNega && " Restrição apenas nega: não há «Concede»."}
        </p>
        <Field label="Buscar ação">
          <Input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Ex.: excluir, vendas" data-testid="matriz-busca" />
        </Field>
        {modulos.map((m) => {
          const oferecidos = m.itens.filter((p) => temEfeito(p.chave));
          const itens = filtro ? oferecidos.filter((p) => `${m.modulo} ${p.nome} ${p.chave}`.toLowerCase().includes(filtro)) : oferecidos;
          if (itens.length === 0) return null;
          const nega = oferecidos.filter((p) => negadas.includes(p.chave)).length;
          const concede = oferecidos.filter((p) => !negadas.includes(p.chave) && inclui(permissoes, p.chave)).length;
          return (
            <details key={m.modulo} className="matriz-modulo" open={!!filtro || undefined} data-testid={`matriz-modulo-${m.modulo}`}>
              <summary>
                <b>{m.modulo}</b>
                <span className="muted num">
                  {concede > 0 && ` ✓ ${concede}`}
                  {nega > 0 && ` ⊘ ${nega}`}
                </span>
              </summary>
              {itens.map((p) => {
                const estado = estadoDaAcao(permissoes, negadas, p.chave);
                return (
                  <div key={p.chave} className="matriz-linha" data-testid={`matriz-linha-${p.chave}`}>
                    <div className="matriz-nome">
                      <span>{p.nome}</span>
                      <small className="muted mono">{p.chave}</small>
                    </div>
                    <Segmentado
                      rotulo={`${p.nome} (${m.modulo})`}
                      valor={estado}
                      opcoes={opcoes}
                      testid={`matriz-${p.chave}`}
                      aoEscolher={(novo) => {
                        // só se concede o que se possui (o servidor também confere); negar é sempre permitido a quem gerencia grupos
                        if (novo === "concede" && !pode(p.chave)) return;
                        aoMudar(aplicarEstado({ permissoes, negadas }, p.chave, novo, catalogo));
                      }}
                    />
                  </div>
                );
              })}
            </details>
          );
        })}
      </section>
    </>
  );
}
