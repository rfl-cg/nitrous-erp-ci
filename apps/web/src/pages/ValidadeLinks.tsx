import type { Schemas } from "@nitrous/api-client";
import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErroLocal } from "../lib/erro";
import { api } from "../lib/session";
import { lerSuporte } from "../lib/suporte";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Button, Field, InputInteiro, Spinner, useToast } from "../ui/ui";

type Dias = Omit<Schemas["ValidadeLinks"], "$schema">;

const CAMPOS: [keyof Dias, string, number][] = [
  ["pedido", "Orçamento e venda", 365],
  ["nota", "DANFE e DANFSe pelo link direto", 1825],
  ["cotacao", "Cotação sem prazo de resposta", 365],
  ["pacote", "Pacote do contador", 365],
  ["promocao", "Imagens e páginas das promoções", 365],
];

/** LINK-01: por quantos dias os links públicos valem, contados do último envio (vale para a empresa toda). */
export function ValidadeLinks() {
  if (lerSuporte()) return null; // o acesso de suporte não lê nem altera os prazos
  return (
    <section className="empresa-form" data-testid="validade-links">
      <h2>Validade dos links públicos</h2>
      <p>Por quantos dias um link enviado ao cliente, ao fornecedor ou ao contador continua abrindo. Vale para a empresa toda e para os próximos envios; enviar de novo renova o prazo.</p>
      <Carregar />
    </section>
  );
}

function Carregar() {
  const q = useQuery({ queryKey: ["validade-links"], queryFn: () => api.call(api.client.GET("/configuracoes/links-publicos")) });
  if (q.isPending) return <Spinner />;
  if (estadoDaLista(q, false) === "erro") return <ErroCarregar q={q} oque="a validade dos links" />;
  return (
    q.data && (
      <>
        <AvisoAtualizar q={q} />
        <Formulario inicial={q.data} />
      </>
    )
  );
}

function Formulario({ inicial }: { inicial: Dias }) {
  const [v, setV] = useState<Record<keyof Dias, number | null>>(() => ({ pedido: inicial.pedido, nota: inicial.nota, cotacao: inicial.cotacao, pacote: inicial.pacote, promocao: inicial.promocao }));
  const [erros, setErros] = useState<Record<string, string>>({});
  const [ocupado, setOcupado] = useState(false);
  const toast = useToast();
  const qc = useQueryClient();
  const salvar = async (e: React.FormEvent) => {
    e.preventDefault();
    setOcupado(true);
    setErros({});
    try {
      const body = { pedido: v.pedido ?? 0, nota: v.nota ?? 0, cotacao: v.cotacao ?? 0, pacote: v.pacote ?? 0, promocao: v.promocao ?? 0 }; // vazio: o servidor recusa com o intervalo
      qc.setQueryData(["validade-links"], await api.call(api.client.PUT("/configuracoes/links-publicos", { body })));
      toast("Validade dos links atualizada");
    } catch (e) {
      if (e instanceof ApiError) setErros(e.fields);
      toast(msgErroLocal(e, "Não foi possível salvar."), "erro");
    } finally {
      setOcupado(false);
    }
  };
  return (
    <form onSubmit={salvar}>
      <fieldset disabled={ocupado}>
        <div className="empresa-grid">
          {CAMPOS.map(([k, rotulo, max]) => (
            <Field key={k} label={`${rotulo} (dias)`} hint={`De 7 a ${max}`} error={erros[k]}>
              <InputInteiro min={7} max={max} required value={v[k]} onChange={(n) => setV((a) => ({ ...a, [k]: n }))} />
            </Field>
          ))}
        </div>
        <div className="empresa-acoes">
          <Button type="submit" className="btn primary" carregando={ocupado}>
            Salvar validade
          </Button>
        </div>
      </fieldset>
    </form>
  );
}
