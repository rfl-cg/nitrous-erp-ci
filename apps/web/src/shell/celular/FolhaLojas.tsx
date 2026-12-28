// CEL-01: a folha «Trocar de loja», com a mesma grade do SELETOR-63.
import { lazy, Suspense } from "react";
import { Folha } from "../../ui/celular/Folha";
import { Spinner } from "../../ui/ui";
import type { Me } from "../../lib/session";
import "../lojas.css";

const GradeLojas = lazy(() => import("../GradeLojas"));

export default function FolhaLojas({ aberta, onFechar, me, onLoja }: { aberta: boolean; onFechar: () => void; me: Me | undefined; onLoja: (id: string, nome: string) => void }) {
  return (
    <Folha aberta={aberta} titulo="Trocar de loja" onFechar={onFechar}>
      <Suspense fallback={<Spinner />}>
        <GradeLojas
          menu
          lojas={me?.lojas ?? []}
          atual={me?.loja_atual.id}
          onEscolher={(id, nome) => {
            onFechar();
            onLoja(id, nome);
          }}
        />
      </Suspense>
    </Folha>
  );
}
