import { useQuery, useQueryClient } from "@tanstack/react-query";
import { fmtDataHora } from "../../lib/datas";
import { msgErroLocal } from "../../lib/erro";
import { api } from "../../lib/session";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Switch, useToast } from "../../ui/ui";

// CD-17: a empresa permite ou não o acesso de suporte e vê quem entrou. Só aparece quando o Nitrous oferece o recurso.
export function AcessoSuporte() {
  const qc = useQueryClient();
  const toast = useToast();
  const consulta = useQuery({ queryKey: ["config-suporte"], queryFn: () => api.call(api.client.GET("/configuracoes/suporte")) });
  const { data } = consulta;
  if (estadoDaLista(consulta, false) === "erro") return <ErroCarregar q={consulta} oque="o acesso de suporte" compacto />;
  if (!data?.disponivel) return null;

  async function mudar(permitido: boolean) {
    try {
      await api.call(api.client.PUT("/configuracoes/suporte", { body: { permitido } }));
      await qc.invalidateQueries({ queryKey: ["config-suporte"] });
      toast(permitido ? "Acesso de suporte permitido." : "Acesso de suporte bloqueado.");
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível salvar."), "erro");
    }
  }

  return (
    <section className="fsec" data-testid="gerais-suporte">
      <header>
        <h2>Acesso de suporte</h2>
        <p>O suporte do Nitrous pode visualizar a sua conta por até 30 minutos, sem alterar nada. CPF, contatos, dados bancários, custo e margem dos produtos, comissões, links e textos livres ficam ocultos. Os valores das contas a pagar e a receber são exibidos, inclusive o total de cada compra.</p>
      </header>
      <div className="toggle-row">
        <div>
          <b>Permitir o acesso de suporte</b>
          <small>Desative a qualquer momento: um acesso aberto é encerrado imediatamente.</small>
        </div>
        <Switch checked={data.permitido} onChange={(b) => void mudar(b)} label="Permitir o acesso de suporte" />
      </div>
      {data.acessos.length > 0 && (
        <ul style={{ margin: 0, padding: 0, listStyle: "none", display: "grid", gap: 8, overflowWrap: "anywhere" }}>
          {data.acessos.map((a) => (
            <li key={a.id}>
              <b>{a.quem}</b> · {fmtDataHora(a.criado_em)} · {a.consultas} {a.consultas === 1 ? "consulta" : "consultas"}
              <br />
              <span className="muted">Motivo: {a.motivo}</span>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
