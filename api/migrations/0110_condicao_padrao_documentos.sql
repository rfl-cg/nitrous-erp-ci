-- OE-11: a condição de pagamento padrão do cliente e do fornecedor (preenche a venda e a compra novas) e a condição
-- usada em cada orçamento, venda e compra. É só um registro de qual condição gerou as parcelas: as parcelas continuam
-- sendo o que vale, e podem ser editadas uma a uma.

-- +goose Up
ALTER TABLE pessoas ADD COLUMN condicao_pagamento_id uuid REFERENCES condicoes_pagamento(id);
ALTER TABLE pedidos ADD COLUMN condicao_pagamento_id uuid REFERENCES condicoes_pagamento(id);
ALTER TABLE compras ADD COLUMN condicao_pagamento_id uuid REFERENCES condicoes_pagamento(id);

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE compras DROP COLUMN condicao_pagamento_id;
ALTER TABLE pedidos DROP COLUMN condicao_pagamento_id;
ALTER TABLE pessoas DROP COLUMN condicao_pagamento_id;
