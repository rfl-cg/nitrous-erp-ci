import { type Schemas } from "@nitrous/api-client";
import { Copy, FilePdf, LinkSimple, Prohibit, WhatsappLogo } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { copiarTexto } from "../../lib/copiar";
import { msgErro } from "../../lib/erro";
import { avisoPopupBloqueado, dataBR, salvarArquivo } from "../../lib/format";
import { useLojas } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { abrirWhatsApp, linkWhatsApp } from "../../lib/whatsapp";
import { api } from "../../lib/session";
import { Empty, Field, Input, Modal, Select, Switch, useConfirm, useToast } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio } from "../../ui/ErroCarregar";
import { QR } from "../../ui/QR";
import { nomeGrupo, useGrupos, useTabelas } from "./comum";
import "./catalogo.css";
import { SelectBusca } from "../../ui/SelectBusca";

type Link = Schemas["CatalogoLink"];
type Criado = Schemas["CatalogoCriado"];

const VALIDADES = [
  { value: "1", label: "1 dia" },
  { value: "3", label: "3 dias" },
  { value: "7", label: "7 dias" },
  { value: "15", label: "15 dias" },
  { value: "30", label: "30 dias" },
  { value: "90", label: "90 dias" },
];

/**
 * Catálogo para o cliente (CAT-01): gera o PDF ou o link público (com QR) com os preços de uma tabela. O cliente vê foto, código,
 * unidade e preço; nunca o custo nem o saldo exato (só «disponível»). O link expira e pode ser revogado.
 */
export function CatalogoModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const tabelas = useTabelas();
  const grupos = useGrupos();
  const lojas = useLojas();
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const [f, setF] = useState({ nome: "", tabela_id: "", grupo_id: "", loja_id: "", so_com_saldo: false, com_contato: true, validade: "7" });
  const [criado, setCriado] = useState<Criado | null>(null);
  const links = useQuery({ queryKey: ["catalogos"], enabled: open, queryFn: () => api.call(api.client.GET("/catalogos")) });
  const filtros = { tabela_id: f.tabela_id || undefined, grupo_id: f.grupo_id || undefined, loja_id: f.loja_id || undefined, so_com_saldo: f.so_com_saldo };

  const gerar = useMutation({
    mutationFn: () => api.call(api.client.POST("/catalogos", { body: { nome: f.nome.trim() || undefined, filtros, validade_dias: Number(f.validade), com_contato: f.com_contato } })),
    onSuccess: (c) => {
      setCriado(c);
      qc.invalidateQueries({ queryKey: ["catalogos"] });
    },
    onError: (e) => toast(msgErro(e, "Não foi possível gerar o link."), "erro"),
  });
  const pdf = useMutation({
    mutationFn: async () => (await api.callBlob(api.client.GET("/catalogos/pdf", { params: { query: { ...filtros, com_contato: f.com_contato } }, parseAs: "blob" }))).blob,
    onSuccess: (b) => salvarArquivo(b, "catalogo.pdf"),
    onError: (e) => toast(msgErro(e, "Não foi possível gerar o PDF."), "erro"),
  });
  const revogar = useMutation({
    mutationFn: (id: string) => api.call(api.client.POST("/catalogos/{id}/revogar", { params: { path: { id } } })),
    onSuccess: (l) => {
      if (criado?.id === l.id) setCriado(null);
      qc.invalidateQueries({ queryKey: ["catalogos"] });
      toast("Link revogado: o catálogo não é mais acessível por ele");
    },
    onError: (e) => toast(msgErro(e, "Não foi possível revogar."), "erro"),
  });

  const copiar = async (url: string) => {
    if (await copiarTexto(url)) toast("Link copiado");
    else toast("Não foi possível copiar. Selecione o link e copie.", "erro");
  };
  const pedirRevogar = async (l: Link) => {
    if (await confirm("Revogar este link?", "O acesso de quem recebeu é encerrado imediatamente. Esta ação não pode ser desfeita; gere outro link se necessário.", "Revogar", true)) revogar.mutate(l.id);
  };
  const fechar = () => {
    setCriado(null);
    onClose();
  };

  return (
    <Modal open={open} onClose={fechar} title="Catálogo para o cliente" wide>
      <div className="cat-gen" data-testid="catalogo-gerador">
        <p className="muted cat-intro">Gere a lista de preços em PDF ou um link com QR para enviar ao cliente. O cliente vê foto, código, unidade e preço; nunca o custo nem o estoque exato.</p>
        <ErroApoio consultas={[[tabelas, OQUE.tabelas], [grupos, OQUE.grupos], [lojas, OQUE.lojas]]} />
        <div className="fgrid cat-form">
          <Field label="Tabela de preço" hint="As regras de preço da tabela já são aplicadas.">
            <Select value={f.tabela_id} onChange={(e) => setF({ ...f, tabela_id: e.target.value })} placeholder="Tabela padrão" options={(tabelas.data ?? []).map((t) => ({ value: t.id, label: t.nome }))} aria-label="Tabela de preço" />
          </Field>
          <Field label="Grupo de produtos">
            <SelectBusca value={f.grupo_id} onChange={(e) => setF({ ...f, grupo_id: e.target.value })} placeholder="Todos os grupos" options={(grupos.data ?? []).map((g) => ({ value: g.id, label: nomeGrupo(g) }))} aria-label="Grupo de produtos" />
          </Field>
          {(lojas.data?.length ?? 0) > 1 && (
            <Field label="Loja do estoque">
              <Select value={f.loja_id} onChange={(e) => setF({ ...f, loja_id: e.target.value })} placeholder="Todas as lojas" options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aria-label="Loja do estoque" />
            </Field>
          )}
          <Field label="Nome do link" hint="Usado apenas para identificação na lista.">
            <Input value={f.nome} maxLength={80} onChange={(e) => setF({ ...f, nome: e.target.value })} placeholder="Ex.: Atacado de dezembro" />
          </Field>
          <Field label="Validade do link">
            <Select value={f.validade} onChange={(e) => setF({ ...f, validade: e.target.value })} options={VALIDADES} aria-label="Validade do link" />
          </Field>
          <div className="cat-switches">
            <label className="cat-sw">
              <Switch checked={f.so_com_saldo} onChange={(v) => setF({ ...f, so_com_saldo: v })} label="Só com saldo" />
              <span>Só produtos com saldo</span>
            </label>
            <label className="cat-sw">
              <Switch checked={f.com_contato} onChange={(v) => setF({ ...f, com_contato: v })} label="Com meu contato" />
              <span>Com meu contato (loja e WhatsApp)</span>
            </label>
          </div>
        </div>
        <div className="cat-acoes">
          <button className="btn" onClick={() => pdf.mutate()} disabled={pdf.isPending} aria-busy={pdf.isPending}>
            <FilePdf className="ic" />
            {pdf.isPending ? "Gerando…" : "Baixar PDF"}
          </button>
          <button className="btn primary" onClick={() => gerar.mutate()} disabled={gerar.isPending} aria-busy={gerar.isPending}>
            <LinkSimple className="ic" />
            {gerar.isPending ? "Gerando…" : "Gerar link com QR"}
          </button>
        </div>

        {criado && (
          <section className="cat-novo" aria-live="polite" data-testid="catalogo-criado">
            <div className="cat-qr">
              <QR texto={criado.url} tamanho={132} alt="QR code do catálogo" />
            </div>
            <div className="cat-link">
              <strong>Link pronto</strong>
              <input readOnly value={criado.url} aria-label="Endereço do catálogo" onFocus={(e) => e.currentTarget.select()} />
              <span className="muted">Válido até {dataBR(criado.valido_ate)}.</span>
              <div className="cat-acoes">
                <button className="btn" onClick={() => copiar(criado.url)}>
                  <Copy className="ic" />
                  Copiar link
                </button>
                <button className="btn" onClick={() => abrirWhatsApp(linkWhatsApp(undefined, `Segue o nosso catálogo de produtos: ${criado.url}`), avisoPopupBloqueado(toast))}>
                  <WhatsappLogo className="ic" />
                  WhatsApp
                </button>
              </div>
            </div>
          </section>
        )}

        <section className="cat-lista" aria-label="Links gerados">
          <h3>Links gerados</h3>
          <CorpoDaLista q={links} oque="os links gerados" vazio={(links.data?.length ?? 0) === 0 ? <Empty title="Nenhum link ainda" text="Gere o primeiro acima. Ele aparece aqui, com a validade, e pode ser revogado a qualquer momento." /> : null}>
            <ul>
              {(links.data ?? []).map((l) => (
                <li key={l.id} data-status={l.status}>
                  <div className="cat-l-info">
                    <strong>{l.nome || "Catálogo sem nome"}</strong>
                    <span className="muted">
                      {l.status === "ativo" ? `Válida até ${dataBR(l.valido_ate)}` : l.status === "expirado" ? `Expirou em ${dataBR(l.valido_ate)}` : `Revogado em ${dataBR(l.revogado_em ?? l.valido_ate)}`}
                      {l.criado_por ? ` · ${l.criado_por}` : ""}
                    </span>
                  </div>
                  <span className={`status ${l.status === "ativo" ? "s-ok" : l.status === "expirado" ? "s-wait" : "s-draft"}`}>{l.status === "ativo" ? "Ativo" : l.status === "expirado" ? "Expirado" : "Revogado"}</span>
                  {l.status === "ativo" && (
                    <button className="btn sm ghost" onClick={() => pedirRevogar(l)} aria-label={`Revogar ${l.nome || "catálogo"}`}>
                      <Prohibit className="ic" />
                      Revogar
                    </button>
                  )}
                </li>
              ))}
            </ul>
          </CorpoDaLista>
        </section>
      </div>
      {node}
    </Modal>
  );
}
