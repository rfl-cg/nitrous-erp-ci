import type { Schemas } from "@nitrous/api-client";
import { ArrowLeft, GitMerge } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { msgErroSimples } from "../../lib/erro";
import { api } from "../../lib/session";
import { Empty, Modal, Spinner, useConfirm, useToast } from "../../ui/ui";
import { PAPEIS, type TipoPessoaRota } from "./comum";
import "./mesclar.css";

type Grupo = Schemas["GrupoDuplicado"];
type Comparativo = Schemas["MesclaComparativo"];

const MOTIVO: Record<string, string> = { documento: "Mesmo CPF/CNPJ", telefone: "Mesmo telefone", nome: "Nome semelhante" };

/** CAD-01: «Possíveis duplicados» de clientes, fornecedores ou transportadoras. Escolhe quem fica, confere campo a campo e mescla. */
export function DuplicadosMesclar({ rota, open, onClose }: { rota: TipoPessoaRota; open: boolean; onClose: () => void }) {
  const cfg = PAPEIS[rota];
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [par, setPar] = useState<{ destino: string; origem: string } | null>(null);
  const [escolhas, setEscolhas] = useState<Record<string, "origem" | "destino">>({});
  // o cadastro que fica em cada grupo (padrão: o mais antigo, que a API manda primeiro)
  const [fica, setFica] = useState<Record<string, string>>({});

  useEffect(() => {
    if (!open) setPar(null);
  }, [open]);

  const lista = useQuery({
    queryKey: [rota, "duplicados"],
    enabled: open,
    queryFn: () => api.call(api.client.GET(`/${rota}/duplicados` as "/clientes/duplicados", {})),
  });
  const comparar = useQuery({
    queryKey: [rota, "mesclar", par?.destino, par?.origem],
    enabled: open && !!par,
    queryFn: () => api.call(api.client.GET(`/${rota}/mesclar/comparar` as "/clientes/mesclar/comparar", { params: { query: { destino_id: par!.destino, origem_id: par!.origem } } })),
  });
  const cmp: Comparativo | undefined = comparar.data;
  useEffect(() => {
    // as escolhas começam no padrão de cada campo; só as divergentes aparecem para trocar
    setEscolhas(Object.fromEntries((cmp?.campos ?? []).map((c) => [c.chave, c.padrao as "origem" | "destino"])));
  }, [cmp]);

  const mesclar = useMutation({
    mutationFn: () =>
      api.call(
        api.client.POST(`/${rota}/mesclar` as "/clientes/mesclar", {
          body: { destino_id: par!.destino, origem_id: par!.origem, escolhas: Object.fromEntries((cmp?.campos ?? []).filter((c) => c.diferente).map((c) => [c.chave, escolhas[c.chave] ?? c.padrao])) },
        }),
      ),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: [rota] });
      qc.invalidateQueries({ queryKey: ["total"] });
      toast(`${cfg.titulo.slice(0, -1)} mesclad${cfg.artigo}. O cadastro absorvido foi inativado.`);
      setPar(null);
    },
    onError: (e) => toast(msgErroSimples(e, "Não foi possível mesclar."), "erro"),
  });

  const confirmar = async () => {
    if (!cmp) return;
    if (
      await confirm(
        `Mesclar ${cfg.nome}s?`,
        `${cmp.origem.nome} (#${cmp.origem.codigo}) será absorvid${cfg.artigo} por ${cmp.destino.nome} (#${cmp.destino.codigo}). Todos os vínculos de ${cfg.artigo === "a" ? "ela" : "ele"} passam para o cadastro mantido, e o absorvido fica inativo. A ação não pode ser desfeita.`,
        "Mesclar",
        true,
      )
    )
      mesclar.mutate();
  };

  const diferentes = useMemo(() => (cmp?.campos ?? []).filter((c) => c.diferente), [cmp]);

  const corpoLista = () => {
    if (lista.isLoading) return <Spinner />;
    if (lista.error) return <p className="mescla-aviso">Não foi possível buscar os duplicados.</p>;
    const grupos: Grupo[] = lista.data?.grupos ?? [];
    if (!grupos.length) return <Empty title="Nenhum possível duplicado" text={`${cfg.artigo === "a" ? "Nenhuma" : "Nenhum"} ${cfg.nome} com CPF/CNPJ, telefone ou nome semelhante.`} />;
    return (
      <div className="mescla" data-testid="mescla-lista">
        {lista.data?.truncado && <p className="mescla-aviso">A comparação de nomes semelhantes atingiu o limite: pode haver mais duplicados do que os exibidos.</p>}
        <p className="mescla-dica">
          Selecione o cadastro que <b>fica</b> em cada grupo e toque em «Mesclar com…» no outro. Os dados podem ser conferidos antes da confirmação. A mesclagem não pode ser desfeita.
        </p>
        {grupos.map((g, gi) => {
          const chave = `${g.motivo}:${g.chave}`;
          const ficaId = fica[chave] ?? g.pessoas[0]?.id;
          return (
            <section className="mescla-grupo" key={chave + gi} data-testid="mescla-grupo">
              <header>
                <span className="mescla-motivo">{MOTIVO[g.motivo] ?? g.motivo}</span>
                <span className="mono">{g.chave}</span>
              </header>
              {g.pessoas.map((p) => (
                <div className="mescla-pessoa" key={p.id}>
                  <label className="rb" aria-label={`Manter ${p.nome}`}>
                    <input type="radio" name={`fica-${gi}`} checked={ficaId === p.id} onChange={() => setFica((f) => ({ ...f, [chave]: p.id }))} />
                  </label>
                  <div className="quem">
                    <b>
                      {p.nome} <span className="mono muted">#{p.codigo}</span>
                    </b>
                    <small>{[p.documento_formatado, p.telefone || p.celular, p.cidade ? `${p.cidade}/${p.uf}` : "", p.email].filter(Boolean).join(" · ") || "Sem outros dados"}</small>
                  </div>
                  <div className="acao">
                    {ficaId === p.id ? (
                      <span className="mescla-fica">Mantido</span>
                    ) : (
                      <button className="btn" onClick={() => setPar({ destino: ficaId, origem: p.id })}>
                        <GitMerge className="ic" />
                        Mesclar com o selecionado
                      </button>
                    )}
                  </div>
                </div>
              ))}
            </section>
          );
        })}
      </div>
    );
  };

  const corpoComparar = () => {
    if (comparar.isLoading || !cmp) return comparar.error ? <p className="mescla-aviso">Não foi possível comparar.</p> : <Spinner />;
    return (
      <div className="mescla" data-testid="mescla-comparar">
        <p className="mescla-dica">
          <b>{cmp.destino.nome}</b> (#{cmp.destino.codigo}) fica. <b>{cmp.origem.nome}</b> (#{cmp.origem.codigo}) é absorvid{cfg.artigo} e fica inativ{cfg.artigo}, sem ser excluíd{cfg.artigo}.
          {diferentes.length ? " Nos campos divergentes, selecione o valor a manter." : " Os dados são iguais: apenas os vínculos do cadastro são alterados."}
        </p>
        {cmp.bloqueio && (
          <p className="mescla-aviso" role="alert" data-testid="mescla-bloqueio">
            {cmp.bloqueio}
          </p>
        )}
        {diferentes.length > 0 && !cmp.bloqueio && (
          <div className="mescla-campos" role="group" aria-label="Campos divergentes">
            <div className="mescla-cab">
              <span>Campo</span>
              <span>Mantido ({cmp.destino.nome})</span>
              <span>Absorvido ({cmp.origem.nome})</span>
            </div>
            {diferentes.map((c) => (
              <div className="mescla-linha" key={c.chave} data-campo={c.chave}>
                <span className="rot">{c.rotulo}</span>
                {(["destino", "origem"] as const).map((lado) => (
                  <label key={lado} className={escolhas[c.chave] === lado ? "on" : ""}>
                    <input type="radio" name={`campo-${c.chave}`} checked={escolhas[c.chave] === lado} onChange={() => setEscolhas((e) => ({ ...e, [c.chave]: lado }))} aria-label={`${c.rotulo}: ${lado === "destino" ? "do cadastro mantido" : "do absorvido"}`} />
                    <span>{c[lado] || "—"}</span>
                  </label>
                ))}
              </div>
            ))}
          </div>
        )}
        <div className="mescla-vinculos">
          <b>Itens transferidos para o cadastro mantido</b>
          {cmp.vinculos.length ? (
            <ul>
              {cmp.vinculos.map((v) => (
                <li key={`${v.tabela}.${v.coluna}`}>
                  <span>{v.rotulo}</span>
                  <b>{v.quantidade}</b>
                </li>
              ))}
            </ul>
          ) : (
            <span className="muted">Nenhum item vinculado ao cadastro absorvido.</span>
          )}
        </div>
        <p className="mescla-dica">Contatos, endereços e etiquetas de ambos são unificados. No consentimento de promoção por e-mail prevalece o mais restritivo. Notas fiscais já emitidas mantêm o XML original.</p>
      </div>
    );
  };

  return (
    <>
      <Modal
        open={open}
        onClose={onClose}
        wide
        title={par ? "Conferir e mesclar" : "Possíveis duplicados"}
        footer={
          par ? (
            <>
              <button className="btn ghost" onClick={() => setPar(null)} disabled={mesclar.isPending}>
                <ArrowLeft className="ic" />
                Voltar
              </button>
              <button className="btn danger" onClick={confirmar} disabled={!cmp || !!cmp.bloqueio || mesclar.isPending} data-testid="mesclar-confirmar">
                <GitMerge className="ic" />
                Mesclar
              </button>
            </>
          ) : (
            <button className="btn" onClick={onClose}>
              Fechar
            </button>
          )
        }
      >
        {par ? corpoComparar() : corpoLista()}
      </Modal>
      {node}
    </>
  );
}
