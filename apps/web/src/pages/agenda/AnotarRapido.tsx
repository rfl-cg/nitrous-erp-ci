import { MagicWand } from "@phosphor-icons/react";
import { useMutation } from "@tanstack/react-query";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { useModoUI } from "../../shell/modo-ui";
import { api } from "../../lib/session";
import { Button, Input, useToast } from "../../ui/ui";
import type { Rascunho } from "./Formulario";

type Cliente = { id: string; nome: string; detalhe?: string };

/**
 * «Anotar rápido» (AG-10): o texto livre («reunião sexta 15h com Maria») vira um RASCUNHO que abre o formulário de sempre, já preenchido,
 * para a pessoa conferir e salvar. Nada é gravado aqui: quem grava é o «Salvar» do formulário. Vários clientes com o nome citado, ou um só
 * apenas parecido, viram uma lista para escolher antes de abrir.
 */
export function AnotarRapido({ aoRascunho }: { aoRascunho: (r: Rascunho) => void }) {
  const toast = useToast();
  const celular = useModoUI() === "celular"; // o campo estreito só comporta o exemplo
  const [texto, setTexto] = useEstadoDaTela("agenda:anotar", "");
  const [candidatos, setCandidatos] = useEstadoDaTela<{ base: Rascunho; lista: Cliente[]; termo: string } | null>("agenda:anotar-clientes", null);
  const abre = (r: Rascunho) => { setCandidatos(null); setTexto(""); aoRascunho(r); };
  const entender = useMutation({
    mutationFn: (t: string) => api.call(api.client.POST("/agenda/anotar-rapido", { body: { texto: t } })),
    onSuccess: (d) => {
      if (!d.entendido) { toast(d.avisos[0] ?? "Não foi possível entender. Informe o que e quando.", "erro"); return; }
      const base: Rascunho = { tipo: d.tipo as Rascunho["tipo"], titulo: d.titulo, descricao: "" };
      if (d.inicio) {
        base.dia = d.inicio.slice(0, 10);
        base.diaTodo = d.dia_todo;
        if (!d.dia_todo) base.horaIni = d.inicio.slice(11, 16);
      }
      if (d.cliente) base.cliente = { id: d.cliente.id, nome: d.cliente.nome };
      if (d.candidatos.length > 0) { setCandidatos({ base, lista: d.candidatos, termo: d.termo_cliente }); return; }
      if (!d.cliente && d.termo_cliente && d.avisos.length) toast(d.avisos[d.avisos.length - 1]!);
      abre(base);
    },
    onError: (e: Error) => toast(e.message || "Não foi possível entender.", "erro"),
  });
  const enviar = () => { if (texto.trim().length >= 1 && !entender.isPending) entender.mutate(texto.trim()); };
  return (
    <div className="ag-anotar" data-testid="agenda-anotar">
      <form onSubmit={(e) => { e.preventDefault(); enviar(); }} role="search" aria-label="Anotar rápido">
        <MagicWand className="ic" aria-hidden />
        <Input
          type="text" value={texto} maxLength={300} onChange={(e) => setTexto(e.target.value)} enterKeyHint="go" autoComplete="off"
          placeholder={celular ? "Ex.: reunião sexta 15h" : "Anotar rápido: reunião sexta 15h com Maria"} aria-label="Anotar rápido" data-testid="agenda-anotar-texto"
        />
        <Button className="btn" type="submit" carregando={entender.isPending} disabled={!texto.trim()} data-testid="agenda-anotar-ir">Anotar</Button>
      </form>
      {candidatos && (
        <div className="ag-anotar-escolha" role="group" aria-label="Cliente" data-testid="agenda-anotar-clientes">
          <small className="muted">
            {candidatos.lista.length > 1 ? `Mais de um cliente para «${candidatos.termo}». Qual deles?` : `Há um cliente semelhante a «${candidatos.termo}». É este?`}
          </small>
          <div className="ag-chips">
            {candidatos.lista.map((c) => (
              <button type="button" key={c.id} onClick={() => abre({ ...candidatos.base, cliente: { id: c.id, nome: c.nome } })} data-testid="agenda-anotar-cliente">
                {c.nome}{c.detalhe ? ` · ${c.detalhe}` : ""}
              </button>
            ))}
            <button type="button" onClick={() => abre(candidatos.base)}>{candidatos.lista.length > 1 ? "Nenhum deles" : "Não é este"}</button>
          </div>
        </div>
      )}
    </div>
  );
}
