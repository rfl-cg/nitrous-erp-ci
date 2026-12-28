import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { msgErro } from "../../lib/erro";
import { copiarTexto } from "../../lib/copiar";
import { useLojas } from "../../lib/listas-apoio";
import { api } from "../../lib/session";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { Button, Field, Input, Modal, Select, Spinner, Switch, Textarea, useToast } from "../../ui/ui";

type Config = Schemas["ConfigLeads"];
type Link = Schemas["LinkLeads"];

/** CRM-G10: configura a entrada de leads (formulário público, loja que recebe e contato novo do WhatsApp). Só administrador. */
export function LeadsConfig({ aberto, aoFechar }: { aberto: boolean; aoFechar: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const lojas = useLojas();
  const q = useQuery({ queryKey: ["leads-config"], enabled: aberto, queryFn: () => api.call(api.client.GET("/campo/prospeccoes/leads/config")) });
  const [f, setF] = useState<Config>();
  const [link, setLink] = useState<Link>();
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);
  useEffect(() => { if (q.data) setF(q.data); }, [q.data]);
  const muda = (c: Partial<Config>) => setF((x) => (x ? { ...x, ...c } : x));

  async function salvar() {
    if (!f) return;
    setSalvando(true);
    setErro("");
    try {
      const { tem_link: _t, ...corpo } = f;
      const novo = await api.call(api.client.PUT("/campo/prospeccoes/leads/config", { body: corpo }));
      setF(novo);
      void qc.invalidateQueries({ queryKey: ["leads-config"] });
      toast("Entrada de leads salva.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar."));
    } finally {
      setSalvando(false);
    }
  }

  async function gerar() {
    setErro("");
    try {
      setLink(await api.call(api.client.POST("/campo/prospeccoes/leads/config/link")));
      // Gerar o link não salva os campos. Preserve o rascunho até a pessoa clicar em Salvar.
      muda({ tem_link: true });
      void qc.invalidateQueries({ queryKey: ["leads-config"], refetchType: "none" });
    } catch (e) {
      setErro(msgErro(e, "Não foi possível gerar o link."));
    }
  }

  const copiar = async (texto: string) => toast((await copiarTexto(texto)) ? "Copiado." : "Não foi possível copiar. Selecione o texto e copie.");

  return (
    <Modal open={aberto} onClose={aoFechar} title="Entrada de leads" wide
      footer={<><Button type="button" onClick={aoFechar}>Fechar</Button><Button type="button" className="primary" carregando={salvando} disabled={!f} onClick={() => void salvar()} data-testid="leads-salvar">Salvar</Button></>}>
      <div className="ps-leads" data-testid="leads-config">
        {q.isPending && <Spinner />}
        {q.isError && <div className="alert" role="alert">Não foi possível carregar a configuração.</div>}
        {erro && <div className="alert" role="alert">{erro}</div>}
        {f && <>
          <p className="muted">Todo lead entra na Prospecção e é atribuído ao vendedor da região (Vendas › Carteira e territórios). Sem região, fica em «Sem vendedor» para o gestor distribuir.</p>
          <ErroOpcoes q={lojas} oque="as lojas" />
          <Field label="Loja que recebe os leads" hint="A ficha precisa de uma loja; aplicada quando quem cadastra não tem loja (formulário, WhatsApp, planilha).">
            <Select aria-label="Loja que recebe os leads" placeholder="Selecione a loja" value={f.loja_id ?? ""} onChange={(e) => muda({ loja_id: e.target.value || undefined })}
              options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} data-testid="leads-loja" />
          </Field>
          <div className="toggle-row">
            <div><b>Formulário público</b><small>Página com o endereço próprio, protegida por verificação anti-robô e limite de envios.</small></div>
            <Switch checked={f.formulario_ativo} onChange={(v) => muda({ formulario_ativo: v })} label="Ativar o formulário público" />
          </div>
          {f.formulario_ativo && <>
            <Field label="Título da página"><Input value={f.titulo} maxLength={80} onChange={(e) => muda({ titulo: e.target.value })} aria-label="Título da página" data-testid="leads-titulo" /></Field>
            <Field label="Texto de apresentação"><Textarea rows={3} maxLength={400} value={f.texto} onChange={(e) => muda({ texto: e.target.value })} aria-label="Texto de apresentação" /></Field>
            <div className="toggle-row"><div><b>Solicitar e-mail</b></div><Switch checked={f.pedir_email} onChange={(v) => muda({ pedir_email: v })} label="Solicitar e-mail" /></div>
            <div className="toggle-row"><div><b>Solicitar cidade, UF e bairro</b><small>Definem o vendedor pela região.</small></div><Switch checked={f.pedir_endereco} onChange={(v) => muda({ pedir_endereco: v })} label="Solicitar cidade e UF" /></div>
            <div className="toggle-row"><div><b>Solicitar mensagem</b></div><Switch checked={f.pedir_mensagem} onChange={(v) => muda({ pedir_mensagem: v })} label="Solicitar mensagem" /></div>
            <div className="ps-leads-link">
              <Button type="button" onClick={() => void gerar()} data-testid="leads-gerar">{f.tem_link ? "Gerar novo link" : "Gerar link"}</Button>
              <small className="muted">{f.tem_link ? "Já existe um link. Por segurança, ele é exibido apenas na geração; um novo link desativa o anterior." : "O endereço é exibido uma única vez, na geração."} Salve antes de divulgar.</small>
              {link && <div className="ps-leads-url" data-testid="leads-url">
                <Input readOnly value={link.url} aria-label="Endereço do formulário" onFocus={(e) => e.currentTarget.select()} />
                <Button type="button" onClick={() => void copiar(link.url)}>Copiar link</Button>
              </div>}
            </div>
          </>}
          <div className="toggle-row">
            <div><b>Contato novo do WhatsApp vira lead</b><small>Contatos novos que ainda não são clientes entram na Prospecção. Desativado por padrão.</small></div>
            <Switch checked={f.whatsapp_cria_lead} onChange={(v) => muda({ whatsapp_cria_lead: v })} label="Contato novo do WhatsApp vira lead" />
          </div>
        </>}
      </div>
    </Modal>
  );
}
