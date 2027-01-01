import { CheckSquare, PhoneCall, Bell } from "@phosphor-icons/react";
import { lazy, Suspense, useState } from "react";
import { useCan } from "../../lib/session";
import { addDias, hojeISO } from "./comum";
import type { Rascunho } from "./Formulario";

const Formulario = lazy(() => import("./Formulario").then((m) => ({ default: m.FormularioItem })));

export type OrigemAgenda = NonNullable<Rascunho["origemTipo"]>;

/**
 * «Agendar retorno» (AG-06) e «Agendar tarefa» / «Lembrar-me» (AG-14): o botão que as telas de cliente, orçamento, venda, lançamento,
 * compra, produto e nota mostram. O formulário (o mesmo da Agenda) só é baixado quando alguém toca, então estas telas quase não crescem.
 * Só aparece para quem tem agenda.editar.
 *
 * - Retorno: informe `cliente` (padrão, como sempre foi).
 * - Tarefa ou lembrete ligados a um registro: `tipo="tarefa"|"lembrete"`, `origemTipo` e `origemId`; o item da Agenda leva de volta com «Ver origem».
 * - Dentro de um menu (⋮), que se desmonta ao fechar, use o modo controlado: `aberto` e `onFechar` no nível da tela, sem botão aqui.
 */
export function AgendarRetorno({ cliente, origemTipo, origemId, titulo, className = "btn", rotulo, tipo = "retorno", aberto: abertoFora, onFechar }: {
  cliente?: { id: string; nome: string };
  origemTipo?: OrigemAgenda;
  origemId?: string;
  titulo?: string;
  className?: string;
  rotulo?: string;
  tipo?: "retorno" | "tarefa" | "lembrete";
  aberto?: boolean;
  onFechar?: () => void;
}) {
  const can = useCan();
  const [abertoDentro, setAberto] = useState(false);
  const controlado = abertoFora !== undefined;
  const aberto = controlado ? abertoFora : abertoDentro;
  if (!can("agenda.editar")) return null;
  const padrao = tipo === "retorno" ? "Agendar retorno" : tipo === "tarefa" ? "Agendar tarefa" : "Lembrar-me";
  const Icone = tipo === "retorno" ? PhoneCall : tipo === "tarefa" ? CheckSquare : Bell;
  const rascunho: Rascunho = {
    tipo,
    titulo: titulo ?? (cliente ? `Retornar para ${cliente.nome}` : ""),
    cliente: cliente ?? null,
    origemTipo: origemTipo ?? (cliente ? "pessoa" : ""),
    origemId: origemId ?? cliente?.id ?? "",
    dia: addDias(hojeISO(), 1),
    horaIni: "09:00",
  };
  const fechar = () => (controlado ? onFechar?.() : setAberto(false));
  return (
    <>
      {!controlado && (
        <button type="button" className={className} onClick={() => setAberto(true)} data-testid={tipo === "retorno" ? "agendar-retorno" : `agendar-${tipo}`}><Icone className="ic" />{rotulo ?? padrao}</button>
      )}
      {aberto && (
        <Suspense fallback={null}>
          <Formulario aberto onFechar={fechar} rascunho={rascunho} />
        </Suspense>
      )}
    </>
  );
}

/**
 * «Agendar tarefa» e «Lembrar-me» no menu ⋮ de um registro (AG-14). O menu se desmonta ao fechar, então o formulário fica na tela
 * (`form`) e o menu só escolhe o tipo (`menu`). Uso: `const ag = useAgendarRegistro("lancamento", id)`; dentro do menu `{ag.menu(close)}`;
 * em qualquer lugar da tela `{ag.form("Tarefa sobre …")}`.
 */
export function useAgendarRegistro(origemTipo: Exclude<OrigemAgenda, "" | "pedido" | "pessoa" | "visita">, origemId: string) {
  const can = useCan();
  const [tipo, setTipo] = useState<"tarefa" | "lembrete" | null>(null);
  const pode = can("agenda.editar");
  return {
    pode,
    abrir: (qual: "tarefa" | "lembrete") => setTipo(qual),
    menu: (close: () => void) => pode && (
      <>
        <button type="button" className="it" onClick={() => { close(); setTipo("tarefa"); }} data-testid="agendar-tarefa"><CheckSquare className="ic" />Agendar tarefa</button>
        <button type="button" className="it" onClick={() => { close(); setTipo("lembrete"); }} data-testid="agendar-lembrete"><Bell className="ic" />Lembrar-me</button>
      </>
    ),
    form: (titulo: string) => <AgendarRetorno tipo={tipo ?? "tarefa"} aberto={tipo !== null} onFechar={() => setTipo(null)} origemTipo={origemTipo} origemId={origemId} titulo={titulo} />,
  };
}
