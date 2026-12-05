-- +goose Up
-- FK POR EMPRESA, SEGUNDA SUBIDA (#344). La 0135 agregó las compuestas (x_id, company_id) →
-- (id, company_id) NOT VALID; aquí se validan contra las filas viejas y se quitan las de una sola
-- columna, que ya no frenan nada que la compuesta no frene. Entra solo después de que la lectura de
-- producción dijo cero filas cruzadas (2026-12-05, ya con la 0135 frenando lo nuevo: 89 FK revisadas
-- en las dos empresas, 0 cruces). Con una sola, el VALIDATE truena y la migración entera se revierte:
-- la API nueva no arranca y el despliegue azul/verde deja la vieja atendiendo.
--
-- VALIDATE toma SHARE UPDATE EXCLUSIVE en el hijo: no frena escrituras. Quitar una FK toma ACCESS
-- EXCLUSIVE un instante en el hijo y el padre; si una caja tiene la tabla, mejor fallar en 3 s.
set local lock_timeout = '3s';

alter table business_settings validate constraint business_settings_updated_by_company_fkey;
alter table cash_transfers validate constraint cash_transfers_created_by_company_fkey;
alter table cash_transfers validate constraint cash_transfers_from_session_id_company_fkey;
alter table cash_transfers validate constraint cash_transfers_to_session_id_company_fkey;
alter table categories validate constraint categories_parent_id_company_fkey;
alter table category_channels validate constraint category_channels_category_id_company_fkey;
alter table category_channels validate constraint category_channels_channel_id_company_fkey;
alter table combo_slot_products validate constraint combo_slot_products_slot_id_company_fkey;
alter table expense_items validate constraint expense_items_expense_id_company_fkey;
alter table expense_payments validate constraint expense_payments_expense_id_company_fkey;
alter table expense_payments validate constraint expense_payments_paid_by_company_fkey;
alter table expense_payments validate constraint expense_payments_payment_method_id_company_fkey;
alter table expense_payments validate constraint expense_payments_register_session_id_company_fkey;
alter table expenses validate constraint expenses_cancelled_by_company_fkey;
alter table expenses validate constraint expenses_category_id_company_fkey;
alter table expenses validate constraint expenses_created_by_company_fkey;
alter table expenses validate constraint expenses_paid_by_company_fkey;
alter table expenses validate constraint expenses_supplier_id_company_fkey;
alter table ingredient_purchase_formats validate constraint ingredient_purchase_formats_ingredient_id_company_fkey;
alter table ingredient_purchase_formats validate constraint ingredient_purchase_formats_supplier_id_company_fkey;
alter table ingredients validate constraint ingredients_composition_confirmed_by_company_fkey;
alter table ingredients validate constraint ingredients_recipe_id_company_fkey;
alter table ingredients validate constraint ingredients_supplier_id_company_fkey;
alter table local_item_exclusions validate constraint local_item_exclusions_decided_by_company_fkey;
alter table modifier_option_platform_prices validate constraint modifier_option_platform_prices_updated_by_company_fkey;
alter table modifier_options validate constraint modifier_options_composition_confirmed_by_company_fkey;
alter table modifier_options validate constraint modifier_options_group_id_company_fkey;
alter table modifier_options validate constraint modifier_options_recipe_id_company_fkey;
alter table order_line_batches validate constraint order_line_batches_order_id_company_fkey;
alter table order_line_modifiers validate constraint order_line_modifiers_order_line_id_company_fkey;
alter table order_lines validate constraint order_lines_cancelled_by_company_fkey;
alter table order_lines validate constraint order_lines_order_id_company_fkey;
alter table order_lines validate constraint order_lines_parent_line_id_company_fkey;
alter table order_payments validate constraint order_payments_bounced_by_company_fkey;
alter table order_payments validate constraint order_payments_order_id_company_fkey;
alter table order_payments validate constraint order_payments_payment_method_id_company_fkey;
alter table order_payments validate constraint order_payments_received_by_company_fkey;
alter table order_payments validate constraint order_payments_register_session_id_company_fkey;
alter table order_refunds validate constraint order_refunds_cash_movement_id_company_fkey;
alter table order_refunds validate constraint order_refunds_order_id_company_fkey;
alter table order_refunds validate constraint order_refunds_order_line_id_company_fkey;
alter table order_refunds validate constraint order_refunds_payment_method_id_company_fkey;
alter table order_refunds validate constraint order_refunds_refunded_by_company_fkey;
alter table orders validate constraint orders_cancelled_by_company_fkey;
alter table orders validate constraint orders_discount_set_by_company_fkey;
alter table orders validate constraint orders_opened_by_company_fkey;
alter table orders validate constraint orders_platform_ref_set_by_company_fkey;
alter table orders validate constraint orders_refunded_by_company_fkey;
alter table orders validate constraint orders_register_session_id_company_fkey;
alter table orders validate constraint orders_written_off_by_company_fkey;
alter table password_reset_tokens validate constraint password_reset_tokens_user_id_company_fkey;
alter table platform_incoming_order_lines validate constraint platform_incoming_order_lines_incoming_order_id_company_fkey;
alter table platform_incoming_order_lines validate constraint platform_incoming_order_lines_parent_line_id_company_fkey;
alter table platform_item_exclusions validate constraint platform_item_exclusions_decided_by_company_fkey;
alter table platform_item_links validate constraint platform_item_links_confirmed_by_company_fkey;
alter table platform_item_links validate constraint platform_item_links_connection_id_company_fkey;
alter table platform_menu_items validate constraint platform_menu_items_read_id_company_fkey;
alter table platform_menu_reads validate constraint platform_menu_reads_connection_id_company_fkey;
alter table platform_price_changes validate constraint platform_price_changes_read_id_company_fkey;
alter table platform_settlements validate constraint platform_settlements_captured_by_company_fkey;
alter table product_modifier_groups validate constraint product_modifier_groups_group_id_company_fkey;
alter table product_platform_prices validate constraint product_platform_prices_updated_by_company_fkey;
alter table products validate constraint products_category_id_company_fkey;
alter table products validate constraint products_composition_confirmed_by_company_fkey;
alter table products validate constraint products_recipe_id_company_fkey;
alter table recipe_items validate constraint recipe_items_ingredient_id_company_fkey;
alter table recipe_items validate constraint recipe_items_recipe_id_company_fkey;
alter table refresh_tokens validate constraint refresh_tokens_user_id_company_fkey;
alter table register_cash_movements validate constraint register_cash_movements_expense_id_company_fkey;
alter table register_cash_movements validate constraint register_cash_movements_session_id_company_fkey;
alter table register_cash_movements validate constraint register_cash_movements_transfer_id_company_fkey;
alter table register_cash_movements validate constraint register_cash_movements_user_id_company_fkey;
alter table register_session_totals validate constraint register_session_totals_payment_method_id_company_fkey;
alter table register_session_totals validate constraint register_session_totals_session_id_company_fkey;
alter table register_sessions validate constraint register_sessions_closed_by_company_fkey;
alter table register_sessions validate constraint register_sessions_opened_by_company_fkey;
alter table register_sessions validate constraint register_sessions_register_id_company_fkey;
alter table session_cash_counts validate constraint session_cash_counts_created_by_company_fkey;
alter table stock_movements validate constraint stock_movements_component_of_product_id_company_fkey;
alter table stock_movements validate constraint stock_movements_expense_id_company_fkey;
alter table stock_movements validate constraint stock_movements_modifier_option_id_company_fkey;
alter table stock_movements validate constraint stock_movements_order_line_id_company_fkey;
alter table stock_movements validate constraint stock_movements_user_id_company_fkey;
alter table stock_out_reports validate constraint stock_out_reports_movement_id_company_fkey;
alter table stock_out_reports validate constraint stock_out_reports_undo_movement_id_company_fkey;
alter table stock_transfers validate constraint stock_transfers_created_by_company_fkey;
alter table supplier_items validate constraint supplier_items_ingredient_id_company_fkey;
alter table supplier_items validate constraint supplier_items_supplier_id_company_fkey;
alter table user_preferences validate constraint user_preferences_user_id_company_fkey;


-- La 0135 agregó unique (id, company_id) en siete padres que ya tenían su *_tenant_key (company_id, id).
-- Dos índices equivalentes y un pg_restore liga las FK al que quiera (el de oid menor tras restaurar):
-- en un respaldo restaurado el Down de la 0135 ya no podía quitar el suyo. Se quita el redundante; las
-- FK que dependan de él se sueltan y se vuelven a poner, y quedan ligadas al *_tenant_key. En
-- producción ninguna debería depender (el *_tenant_key es más viejo), pero no se da por hecho.
-- +goose StatementBegin
do $$
declare
  t text;
  fk record;
  readd text[];
begin
  foreach t in array array['expense_categories', 'payment_methods', 'platform_connections', 'register_cash_movements', 'register_sessions', 'suppliers', 'users'] loop
    readd := '{}';
    for fk in
      select c.conrelid::regclass::text as rel, c.conname, pg_get_constraintdef(c.oid) as def
        from pg_constraint c
       where c.contype = 'f'
         and c.conindid = (select conindid from pg_constraint
                            where conrelid = t::regclass and conname = t || '_id_company_key')
    loop
      execute format('alter table %s drop constraint %I', fk.rel, fk.conname);
      readd := readd || format('alter table %s add constraint %I %s', fk.rel, fk.conname, fk.def);
    end loop;
    execute format('alter table %I drop constraint %I', t, t || '_id_company_key');
    for i in 1 .. coalesce(array_length(readd, 1), 0) loop
      execute readd[i];
    end loop;
  end loop;
end $$;
-- +goose StatementEnd

alter table business_settings drop constraint business_settings_updated_by_fkey;
alter table cash_transfers drop constraint cash_transfers_created_by_fkey;
alter table cash_transfers drop constraint cash_transfers_from_session_id_fkey;
alter table cash_transfers drop constraint cash_transfers_to_session_id_fkey;
alter table categories drop constraint categories_parent_id_fkey;
alter table category_channels drop constraint category_channels_category_id_fkey;
alter table category_channels drop constraint category_channels_channel_id_fkey;
alter table combo_slot_products drop constraint combo_slot_products_slot_id_fkey;
alter table expense_items drop constraint expense_items_expense_id_fkey;
alter table expense_payments drop constraint expense_payments_expense_id_fkey;
alter table expense_payments drop constraint expense_payments_paid_by_fkey;
alter table expense_payments drop constraint expense_payments_payment_method_id_fkey;
alter table expense_payments drop constraint expense_payments_register_session_id_fkey;
alter table expenses drop constraint expenses_cancelled_by_fkey;
alter table expenses drop constraint expenses_category_id_fkey;
alter table expenses drop constraint expenses_created_by_fkey;
alter table expenses drop constraint expenses_paid_by_fkey;
alter table expenses drop constraint expenses_supplier_id_fkey;
alter table ingredient_purchase_formats drop constraint ingredient_purchase_formats_ingredient_id_fkey;
alter table ingredient_purchase_formats drop constraint ingredient_purchase_formats_supplier_id_fkey;
alter table ingredients drop constraint ingredients_composition_confirmed_by_fkey;
alter table ingredients drop constraint ingredients_recipe_id_fkey;
alter table ingredients drop constraint ingredients_supplier_id_fkey;
alter table local_item_exclusions drop constraint local_item_exclusions_decided_by_fkey;
alter table modifier_option_platform_prices drop constraint modifier_option_platform_prices_updated_by_fkey;
alter table modifier_options drop constraint modifier_options_composition_confirmed_by_fkey;
alter table modifier_options drop constraint modifier_options_group_id_fkey;
alter table modifier_options drop constraint modifier_options_recipe_id_fkey;
alter table order_line_batches drop constraint order_line_batches_order_id_fkey;
alter table order_line_modifiers drop constraint order_line_modifiers_order_line_id_fkey;
alter table order_lines drop constraint order_lines_cancelled_by_fkey;
alter table order_lines drop constraint order_lines_order_id_fkey;
alter table order_lines drop constraint order_lines_parent_line_id_fkey;
alter table order_payments drop constraint order_payments_bounced_by_fkey;
alter table order_payments drop constraint order_payments_order_id_fkey;
alter table order_payments drop constraint order_payments_payment_method_id_fkey;
alter table order_payments drop constraint order_payments_received_by_fkey;
alter table order_payments drop constraint order_payments_register_session_id_fkey;
alter table order_refunds drop constraint order_refunds_cash_movement_id_fkey;
alter table order_refunds drop constraint order_refunds_order_id_fkey;
alter table order_refunds drop constraint order_refunds_order_line_id_fkey;
alter table order_refunds drop constraint order_refunds_payment_method_id_fkey;
alter table order_refunds drop constraint order_refunds_refunded_by_fkey;
alter table orders drop constraint orders_cancelled_by_fkey;
alter table orders drop constraint orders_discount_set_by_fkey;
alter table orders drop constraint orders_opened_by_fkey;
alter table orders drop constraint orders_platform_ref_set_by_fkey;
alter table orders drop constraint orders_refunded_by_fkey;
alter table orders drop constraint orders_register_session_id_fkey;
alter table orders drop constraint orders_written_off_by_fkey;
alter table password_reset_tokens drop constraint password_reset_tokens_user_id_fkey;
alter table platform_incoming_order_lines drop constraint platform_incoming_order_lines_incoming_order_id_fkey;
alter table platform_incoming_order_lines drop constraint platform_incoming_order_lines_parent_line_id_fkey;
alter table platform_item_exclusions drop constraint platform_item_exclusions_decided_by_fkey;
alter table platform_item_links drop constraint platform_item_links_confirmed_by_fkey;
alter table platform_item_links drop constraint platform_item_links_connection_id_fkey;
alter table platform_menu_items drop constraint platform_menu_items_read_id_fkey;
alter table platform_menu_reads drop constraint platform_menu_reads_connection_id_fkey;
alter table platform_price_changes drop constraint platform_price_changes_read_id_fkey;
alter table platform_settlements drop constraint platform_settlements_captured_by_fkey;
alter table product_modifier_groups drop constraint product_modifier_groups_group_id_fkey;
alter table product_platform_prices drop constraint product_platform_prices_updated_by_fkey;
alter table products drop constraint products_category_id_fkey;
alter table products drop constraint products_composition_confirmed_by_fkey;
alter table products drop constraint products_recipe_id_fkey;
alter table recipe_items drop constraint recipe_items_ingredient_id_fkey;
alter table recipe_items drop constraint recipe_items_recipe_id_fkey;
alter table refresh_tokens drop constraint refresh_tokens_user_id_fkey;
alter table register_cash_movements drop constraint register_cash_movements_expense_id_fkey;
alter table register_cash_movements drop constraint register_cash_movements_session_id_fkey;
alter table register_cash_movements drop constraint register_cash_movements_transfer_id_fkey;
alter table register_cash_movements drop constraint register_cash_movements_user_id_fkey;
alter table register_session_totals drop constraint register_session_totals_payment_method_id_fkey;
alter table register_session_totals drop constraint register_session_totals_session_id_fkey;
alter table register_sessions drop constraint register_sessions_closed_by_fkey;
alter table register_sessions drop constraint register_sessions_opened_by_fkey;
alter table register_sessions drop constraint register_sessions_register_id_fkey;
alter table session_cash_counts drop constraint session_cash_counts_created_by_fkey;
alter table stock_movements drop constraint stock_movements_component_of_product_id_fkey;
alter table stock_movements drop constraint stock_movements_expense_id_fkey;
alter table stock_movements drop constraint stock_movements_modifier_option_id_fkey;
alter table stock_movements drop constraint stock_movements_order_line_id_fkey;
alter table stock_movements drop constraint stock_movements_user_id_fkey;
alter table stock_out_reports drop constraint stock_out_reports_movement_id_fkey;
alter table stock_out_reports drop constraint stock_out_reports_undo_movement_id_fkey;
alter table stock_transfers drop constraint stock_transfers_created_by_fkey;
alter table supplier_items drop constraint supplier_items_ingredient_id_fkey;
alter table supplier_items drop constraint supplier_items_supplier_id_fkey;
alter table user_preferences drop constraint user_preferences_user_id_fkey;

-- +goose Down
set local lock_timeout = '3s';

-- Los siete uniques que la 0135 dejó, para que su Down los encuentre.
alter table expense_categories add constraint expense_categories_id_company_key unique (id, company_id);
alter table payment_methods add constraint payment_methods_id_company_key unique (id, company_id);
alter table platform_connections add constraint platform_connections_id_company_key unique (id, company_id);
alter table register_cash_movements add constraint register_cash_movements_id_company_key unique (id, company_id);
alter table register_sessions add constraint register_sessions_id_company_key unique (id, company_id);
alter table suppliers add constraint suppliers_id_company_key unique (id, company_id);
alter table users add constraint users_id_company_key unique (id, company_id);

-- Las de una sola columna vuelven tal como eran a la 0134; las compuestas quedan validadas, y el
-- Down de la 0135 las quita.
alter table business_settings add constraint business_settings_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id);
alter table cash_transfers add constraint cash_transfers_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id);
alter table cash_transfers add constraint cash_transfers_from_session_id_fkey FOREIGN KEY (from_session_id) REFERENCES register_sessions(id);
alter table cash_transfers add constraint cash_transfers_to_session_id_fkey FOREIGN KEY (to_session_id) REFERENCES register_sessions(id);
alter table categories add constraint categories_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES categories(id);
alter table category_channels add constraint category_channels_category_id_fkey FOREIGN KEY (category_id) REFERENCES categories(id) ON DELETE CASCADE;
alter table category_channels add constraint category_channels_channel_id_fkey FOREIGN KEY (channel_id) REFERENCES channels(id);
alter table combo_slot_products add constraint combo_slot_products_slot_id_fkey FOREIGN KEY (slot_id) REFERENCES combo_slots(id) ON DELETE CASCADE;
alter table expense_items add constraint expense_items_expense_id_fkey FOREIGN KEY (expense_id) REFERENCES expenses(id) ON DELETE CASCADE;
alter table expense_payments add constraint expense_payments_expense_id_fkey FOREIGN KEY (expense_id) REFERENCES expenses(id) ON DELETE CASCADE;
alter table expense_payments add constraint expense_payments_paid_by_fkey FOREIGN KEY (paid_by) REFERENCES users(id);
alter table expense_payments add constraint expense_payments_payment_method_id_fkey FOREIGN KEY (payment_method_id) REFERENCES payment_methods(id);
alter table expense_payments add constraint expense_payments_register_session_id_fkey FOREIGN KEY (register_session_id) REFERENCES register_sessions(id);
alter table expenses add constraint expenses_cancelled_by_fkey FOREIGN KEY (cancelled_by) REFERENCES users(id);
alter table expenses add constraint expenses_category_id_fkey FOREIGN KEY (category_id) REFERENCES expense_categories(id);
alter table expenses add constraint expenses_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id);
alter table expenses add constraint expenses_paid_by_fkey FOREIGN KEY (paid_by) REFERENCES users(id);
alter table expenses add constraint expenses_supplier_id_fkey FOREIGN KEY (supplier_id) REFERENCES suppliers(id);
alter table ingredient_purchase_formats add constraint ingredient_purchase_formats_ingredient_id_fkey FOREIGN KEY (ingredient_id) REFERENCES ingredients(id) ON DELETE CASCADE;
alter table ingredient_purchase_formats add constraint ingredient_purchase_formats_supplier_id_fkey FOREIGN KEY (supplier_id) REFERENCES suppliers(id);
alter table ingredients add constraint ingredients_composition_confirmed_by_fkey FOREIGN KEY (composition_confirmed_by) REFERENCES users(id) ON DELETE SET NULL;
alter table ingredients add constraint ingredients_recipe_id_fkey FOREIGN KEY (recipe_id) REFERENCES recipes(id);
alter table ingredients add constraint ingredients_supplier_id_fkey FOREIGN KEY (supplier_id) REFERENCES suppliers(id);
alter table local_item_exclusions add constraint local_item_exclusions_decided_by_fkey FOREIGN KEY (decided_by) REFERENCES users(id);
alter table modifier_option_platform_prices add constraint modifier_option_platform_prices_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id);
alter table modifier_options add constraint modifier_options_composition_confirmed_by_fkey FOREIGN KEY (composition_confirmed_by) REFERENCES users(id) ON DELETE SET NULL;
alter table modifier_options add constraint modifier_options_group_id_fkey FOREIGN KEY (group_id) REFERENCES modifier_groups(id) ON DELETE CASCADE;
alter table modifier_options add constraint modifier_options_recipe_id_fkey FOREIGN KEY (recipe_id) REFERENCES recipes(id);
alter table order_line_batches add constraint order_line_batches_order_id_fkey FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE CASCADE;
alter table order_line_modifiers add constraint order_line_modifiers_order_line_id_fkey FOREIGN KEY (order_line_id) REFERENCES order_lines(id) ON DELETE CASCADE;
alter table order_lines add constraint order_lines_cancelled_by_fkey FOREIGN KEY (cancelled_by) REFERENCES users(id);
alter table order_lines add constraint order_lines_order_id_fkey FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE CASCADE;
alter table order_lines add constraint order_lines_parent_line_id_fkey FOREIGN KEY (parent_line_id) REFERENCES order_lines(id);
alter table order_payments add constraint order_payments_bounced_by_fkey FOREIGN KEY (bounced_by) REFERENCES users(id) ON DELETE RESTRICT;
alter table order_payments add constraint order_payments_order_id_fkey FOREIGN KEY (order_id) REFERENCES orders(id);
alter table order_payments add constraint order_payments_payment_method_id_fkey FOREIGN KEY (payment_method_id) REFERENCES payment_methods(id);
alter table order_payments add constraint order_payments_received_by_fkey FOREIGN KEY (received_by) REFERENCES users(id);
alter table order_payments add constraint order_payments_register_session_id_fkey FOREIGN KEY (register_session_id) REFERENCES register_sessions(id);
alter table order_refunds add constraint order_refunds_cash_movement_id_fkey FOREIGN KEY (cash_movement_id) REFERENCES register_cash_movements(id) ON DELETE SET NULL;
alter table order_refunds add constraint order_refunds_order_id_fkey FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE CASCADE;
alter table order_refunds add constraint order_refunds_order_line_id_fkey FOREIGN KEY (order_line_id) REFERENCES order_lines(id) ON DELETE RESTRICT;
alter table order_refunds add constraint order_refunds_payment_method_id_fkey FOREIGN KEY (payment_method_id) REFERENCES payment_methods(id);
alter table order_refunds add constraint order_refunds_refunded_by_fkey FOREIGN KEY (refunded_by) REFERENCES users(id);
alter table orders add constraint orders_cancelled_by_fkey FOREIGN KEY (cancelled_by) REFERENCES users(id);
alter table orders add constraint orders_discount_set_by_fkey FOREIGN KEY (discount_set_by) REFERENCES users(id);
alter table orders add constraint orders_opened_by_fkey FOREIGN KEY (opened_by) REFERENCES users(id);
alter table orders add constraint orders_platform_ref_set_by_fkey FOREIGN KEY (platform_ref_set_by) REFERENCES users(id);
alter table orders add constraint orders_refunded_by_fkey FOREIGN KEY (refunded_by) REFERENCES users(id);
alter table orders add constraint orders_register_session_id_fkey FOREIGN KEY (register_session_id) REFERENCES register_sessions(id);
alter table orders add constraint orders_written_off_by_fkey FOREIGN KEY (written_off_by) REFERENCES users(id) ON DELETE RESTRICT;
alter table password_reset_tokens add constraint password_reset_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
alter table platform_incoming_order_lines add constraint platform_incoming_order_lines_incoming_order_id_fkey FOREIGN KEY (incoming_order_id) REFERENCES platform_incoming_orders(id) ON DELETE CASCADE;
alter table platform_incoming_order_lines add constraint platform_incoming_order_lines_parent_line_id_fkey FOREIGN KEY (parent_line_id) REFERENCES platform_incoming_order_lines(id) ON DELETE CASCADE;
alter table platform_item_exclusions add constraint platform_item_exclusions_decided_by_fkey FOREIGN KEY (decided_by) REFERENCES users(id);
alter table platform_item_links add constraint platform_item_links_confirmed_by_fkey FOREIGN KEY (confirmed_by) REFERENCES users(id) ON DELETE SET NULL;
alter table platform_item_links add constraint platform_item_links_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES platform_connections(id) ON DELETE CASCADE;
alter table platform_menu_items add constraint platform_menu_items_read_id_fkey FOREIGN KEY (read_id) REFERENCES platform_menu_reads(id) ON DELETE CASCADE;
alter table platform_menu_reads add constraint platform_menu_reads_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES platform_connections(id) ON DELETE CASCADE;
alter table platform_price_changes add constraint platform_price_changes_read_id_fkey FOREIGN KEY (read_id) REFERENCES platform_menu_reads(id) ON DELETE CASCADE;
alter table platform_settlements add constraint platform_settlements_captured_by_fkey FOREIGN KEY (captured_by) REFERENCES users(id);
alter table product_modifier_groups add constraint product_modifier_groups_group_id_fkey FOREIGN KEY (group_id) REFERENCES modifier_groups(id);
alter table product_platform_prices add constraint product_platform_prices_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES users(id);
alter table products add constraint products_category_id_fkey FOREIGN KEY (category_id) REFERENCES categories(id);
alter table products add constraint products_composition_confirmed_by_fkey FOREIGN KEY (composition_confirmed_by) REFERENCES users(id) ON DELETE SET NULL;
alter table products add constraint products_recipe_id_fkey FOREIGN KEY (recipe_id) REFERENCES recipes(id);
alter table recipe_items add constraint recipe_items_ingredient_id_fkey FOREIGN KEY (ingredient_id) REFERENCES ingredients(id);
alter table recipe_items add constraint recipe_items_recipe_id_fkey FOREIGN KEY (recipe_id) REFERENCES recipes(id) ON DELETE CASCADE;
alter table refresh_tokens add constraint refresh_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
alter table register_cash_movements add constraint register_cash_movements_expense_id_fkey FOREIGN KEY (expense_id) REFERENCES expenses(id);
alter table register_cash_movements add constraint register_cash_movements_session_id_fkey FOREIGN KEY (session_id) REFERENCES register_sessions(id);
alter table register_cash_movements add constraint register_cash_movements_transfer_id_fkey FOREIGN KEY (transfer_id) REFERENCES cash_transfers(id);
alter table register_cash_movements add constraint register_cash_movements_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id);
alter table register_session_totals add constraint register_session_totals_payment_method_id_fkey FOREIGN KEY (payment_method_id) REFERENCES payment_methods(id);
alter table register_session_totals add constraint register_session_totals_session_id_fkey FOREIGN KEY (session_id) REFERENCES register_sessions(id) ON DELETE CASCADE;
alter table register_sessions add constraint register_sessions_closed_by_fkey FOREIGN KEY (closed_by) REFERENCES users(id);
alter table register_sessions add constraint register_sessions_opened_by_fkey FOREIGN KEY (opened_by) REFERENCES users(id);
alter table register_sessions add constraint register_sessions_register_id_fkey FOREIGN KEY (register_id) REFERENCES cash_registers(id);
alter table session_cash_counts add constraint session_cash_counts_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id);
alter table stock_movements add constraint stock_movements_component_of_product_id_fkey FOREIGN KEY (component_of_product_id) REFERENCES products(id) ON DELETE SET NULL;
alter table stock_movements add constraint stock_movements_expense_id_fkey FOREIGN KEY (expense_id) REFERENCES expenses(id);
alter table stock_movements add constraint stock_movements_modifier_option_id_fkey FOREIGN KEY (modifier_option_id) REFERENCES modifier_options(id) ON DELETE SET NULL;
alter table stock_movements add constraint stock_movements_order_line_id_fkey FOREIGN KEY (order_line_id) REFERENCES order_lines(id) ON DELETE SET NULL;
alter table stock_movements add constraint stock_movements_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id);
alter table stock_out_reports add constraint stock_out_reports_movement_id_fkey FOREIGN KEY (movement_id) REFERENCES stock_movements(id);
alter table stock_out_reports add constraint stock_out_reports_undo_movement_id_fkey FOREIGN KEY (undo_movement_id) REFERENCES stock_movements(id);
alter table stock_transfers add constraint stock_transfers_created_by_fkey FOREIGN KEY (created_by) REFERENCES users(id);
alter table supplier_items add constraint supplier_items_ingredient_id_fkey FOREIGN KEY (ingredient_id) REFERENCES ingredients(id) ON DELETE CASCADE;
alter table supplier_items add constraint supplier_items_supplier_id_fkey FOREIGN KEY (supplier_id) REFERENCES suppliers(id) ON DELETE CASCADE;
alter table user_preferences add constraint user_preferences_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

-- Y las compuestas vuelven NOT VALID, como las dejó la 0135: si no, bajar y volver a subir no revisa
-- nada (un VALIDATE sobre una FK ya validada es un no-op).
alter table business_settings drop constraint business_settings_updated_by_company_fkey;
alter table business_settings add constraint business_settings_updated_by_company_fkey
  foreign key (updated_by, company_id) references users (id, company_id) not valid;
alter table cash_transfers drop constraint cash_transfers_created_by_company_fkey;
alter table cash_transfers add constraint cash_transfers_created_by_company_fkey
  foreign key (created_by, company_id) references users (id, company_id) not valid;
alter table cash_transfers drop constraint cash_transfers_from_session_id_company_fkey;
alter table cash_transfers add constraint cash_transfers_from_session_id_company_fkey
  foreign key (from_session_id, company_id) references register_sessions (id, company_id) not valid;
alter table cash_transfers drop constraint cash_transfers_to_session_id_company_fkey;
alter table cash_transfers add constraint cash_transfers_to_session_id_company_fkey
  foreign key (to_session_id, company_id) references register_sessions (id, company_id) not valid;
alter table categories drop constraint categories_parent_id_company_fkey;
alter table categories add constraint categories_parent_id_company_fkey
  foreign key (parent_id, company_id) references categories (id, company_id) not valid;
alter table category_channels drop constraint category_channels_category_id_company_fkey;
alter table category_channels add constraint category_channels_category_id_company_fkey
  foreign key (category_id, company_id) references categories (id, company_id) on delete cascade not valid;
alter table category_channels drop constraint category_channels_channel_id_company_fkey;
alter table category_channels add constraint category_channels_channel_id_company_fkey
  foreign key (channel_id, company_id) references channels (id, company_id) not valid;
alter table combo_slot_products drop constraint combo_slot_products_slot_id_company_fkey;
alter table combo_slot_products add constraint combo_slot_products_slot_id_company_fkey
  foreign key (slot_id, company_id) references combo_slots (id, company_id) on delete cascade not valid;
alter table expense_items drop constraint expense_items_expense_id_company_fkey;
alter table expense_items add constraint expense_items_expense_id_company_fkey
  foreign key (expense_id, company_id) references expenses (id, company_id) on delete cascade not valid;
alter table expense_payments drop constraint expense_payments_expense_id_company_fkey;
alter table expense_payments add constraint expense_payments_expense_id_company_fkey
  foreign key (expense_id, company_id) references expenses (id, company_id) on delete cascade not valid;
alter table expense_payments drop constraint expense_payments_paid_by_company_fkey;
alter table expense_payments add constraint expense_payments_paid_by_company_fkey
  foreign key (paid_by, company_id) references users (id, company_id) not valid;
alter table expense_payments drop constraint expense_payments_payment_method_id_company_fkey;
alter table expense_payments add constraint expense_payments_payment_method_id_company_fkey
  foreign key (payment_method_id, company_id) references payment_methods (id, company_id) not valid;
alter table expense_payments drop constraint expense_payments_register_session_id_company_fkey;
alter table expense_payments add constraint expense_payments_register_session_id_company_fkey
  foreign key (register_session_id, company_id) references register_sessions (id, company_id) not valid;
alter table expenses drop constraint expenses_cancelled_by_company_fkey;
alter table expenses add constraint expenses_cancelled_by_company_fkey
  foreign key (cancelled_by, company_id) references users (id, company_id) not valid;
alter table expenses drop constraint expenses_category_id_company_fkey;
alter table expenses add constraint expenses_category_id_company_fkey
  foreign key (category_id, company_id) references expense_categories (id, company_id) not valid;
alter table expenses drop constraint expenses_created_by_company_fkey;
alter table expenses add constraint expenses_created_by_company_fkey
  foreign key (created_by, company_id) references users (id, company_id) not valid;
alter table expenses drop constraint expenses_paid_by_company_fkey;
alter table expenses add constraint expenses_paid_by_company_fkey
  foreign key (paid_by, company_id) references users (id, company_id) not valid;
alter table expenses drop constraint expenses_supplier_id_company_fkey;
alter table expenses add constraint expenses_supplier_id_company_fkey
  foreign key (supplier_id, company_id) references suppliers (id, company_id) not valid;
alter table ingredient_purchase_formats drop constraint ingredient_purchase_formats_ingredient_id_company_fkey;
alter table ingredient_purchase_formats add constraint ingredient_purchase_formats_ingredient_id_company_fkey
  foreign key (ingredient_id, company_id) references ingredients (id, company_id) on delete cascade not valid;
alter table ingredient_purchase_formats drop constraint ingredient_purchase_formats_supplier_id_company_fkey;
alter table ingredient_purchase_formats add constraint ingredient_purchase_formats_supplier_id_company_fkey
  foreign key (supplier_id, company_id) references suppliers (id, company_id) not valid;
alter table ingredients drop constraint ingredients_composition_confirmed_by_company_fkey;
alter table ingredients add constraint ingredients_composition_confirmed_by_company_fkey
  foreign key (composition_confirmed_by, company_id) references users (id, company_id) on delete set null (composition_confirmed_by) not valid;
alter table ingredients drop constraint ingredients_recipe_id_company_fkey;
alter table ingredients add constraint ingredients_recipe_id_company_fkey
  foreign key (recipe_id, company_id) references recipes (id, company_id) not valid;
alter table ingredients drop constraint ingredients_supplier_id_company_fkey;
alter table ingredients add constraint ingredients_supplier_id_company_fkey
  foreign key (supplier_id, company_id) references suppliers (id, company_id) not valid;
alter table local_item_exclusions drop constraint local_item_exclusions_decided_by_company_fkey;
alter table local_item_exclusions add constraint local_item_exclusions_decided_by_company_fkey
  foreign key (decided_by, company_id) references users (id, company_id) not valid;
alter table modifier_option_platform_prices drop constraint modifier_option_platform_prices_updated_by_company_fkey;
alter table modifier_option_platform_prices add constraint modifier_option_platform_prices_updated_by_company_fkey
  foreign key (updated_by, company_id) references users (id, company_id) not valid;
alter table modifier_options drop constraint modifier_options_composition_confirmed_by_company_fkey;
alter table modifier_options add constraint modifier_options_composition_confirmed_by_company_fkey
  foreign key (composition_confirmed_by, company_id) references users (id, company_id) on delete set null (composition_confirmed_by) not valid;
alter table modifier_options drop constraint modifier_options_group_id_company_fkey;
alter table modifier_options add constraint modifier_options_group_id_company_fkey
  foreign key (group_id, company_id) references modifier_groups (id, company_id) on delete cascade not valid;
alter table modifier_options drop constraint modifier_options_recipe_id_company_fkey;
alter table modifier_options add constraint modifier_options_recipe_id_company_fkey
  foreign key (recipe_id, company_id) references recipes (id, company_id) not valid;
alter table order_line_batches drop constraint order_line_batches_order_id_company_fkey;
alter table order_line_batches add constraint order_line_batches_order_id_company_fkey
  foreign key (order_id, company_id) references orders (id, company_id) on delete cascade not valid;
alter table order_line_modifiers drop constraint order_line_modifiers_order_line_id_company_fkey;
alter table order_line_modifiers add constraint order_line_modifiers_order_line_id_company_fkey
  foreign key (order_line_id, company_id) references order_lines (id, company_id) on delete cascade not valid;
alter table order_lines drop constraint order_lines_cancelled_by_company_fkey;
alter table order_lines add constraint order_lines_cancelled_by_company_fkey
  foreign key (cancelled_by, company_id) references users (id, company_id) not valid;
alter table order_lines drop constraint order_lines_order_id_company_fkey;
alter table order_lines add constraint order_lines_order_id_company_fkey
  foreign key (order_id, company_id) references orders (id, company_id) on delete cascade not valid;
alter table order_lines drop constraint order_lines_parent_line_id_company_fkey;
alter table order_lines add constraint order_lines_parent_line_id_company_fkey
  foreign key (parent_line_id, company_id) references order_lines (id, company_id) not valid;
alter table order_payments drop constraint order_payments_bounced_by_company_fkey;
alter table order_payments add constraint order_payments_bounced_by_company_fkey
  foreign key (bounced_by, company_id) references users (id, company_id) on delete restrict not valid;
alter table order_payments drop constraint order_payments_order_id_company_fkey;
alter table order_payments add constraint order_payments_order_id_company_fkey
  foreign key (order_id, company_id) references orders (id, company_id) not valid;
alter table order_payments drop constraint order_payments_payment_method_id_company_fkey;
alter table order_payments add constraint order_payments_payment_method_id_company_fkey
  foreign key (payment_method_id, company_id) references payment_methods (id, company_id) not valid;
alter table order_payments drop constraint order_payments_received_by_company_fkey;
alter table order_payments add constraint order_payments_received_by_company_fkey
  foreign key (received_by, company_id) references users (id, company_id) not valid;
alter table order_payments drop constraint order_payments_register_session_id_company_fkey;
alter table order_payments add constraint order_payments_register_session_id_company_fkey
  foreign key (register_session_id, company_id) references register_sessions (id, company_id) not valid;
alter table order_refunds drop constraint order_refunds_cash_movement_id_company_fkey;
alter table order_refunds add constraint order_refunds_cash_movement_id_company_fkey
  foreign key (cash_movement_id, company_id) references register_cash_movements (id, company_id) on delete set null (cash_movement_id) not valid;
alter table order_refunds drop constraint order_refunds_order_id_company_fkey;
alter table order_refunds add constraint order_refunds_order_id_company_fkey
  foreign key (order_id, company_id) references orders (id, company_id) on delete cascade not valid;
alter table order_refunds drop constraint order_refunds_order_line_id_company_fkey;
alter table order_refunds add constraint order_refunds_order_line_id_company_fkey
  foreign key (order_line_id, company_id) references order_lines (id, company_id) on delete restrict not valid;
alter table order_refunds drop constraint order_refunds_payment_method_id_company_fkey;
alter table order_refunds add constraint order_refunds_payment_method_id_company_fkey
  foreign key (payment_method_id, company_id) references payment_methods (id, company_id) not valid;
alter table order_refunds drop constraint order_refunds_refunded_by_company_fkey;
alter table order_refunds add constraint order_refunds_refunded_by_company_fkey
  foreign key (refunded_by, company_id) references users (id, company_id) not valid;
alter table orders drop constraint orders_cancelled_by_company_fkey;
alter table orders add constraint orders_cancelled_by_company_fkey
  foreign key (cancelled_by, company_id) references users (id, company_id) not valid;
alter table orders drop constraint orders_discount_set_by_company_fkey;
alter table orders add constraint orders_discount_set_by_company_fkey
  foreign key (discount_set_by, company_id) references users (id, company_id) not valid;
alter table orders drop constraint orders_opened_by_company_fkey;
alter table orders add constraint orders_opened_by_company_fkey
  foreign key (opened_by, company_id) references users (id, company_id) not valid;
alter table orders drop constraint orders_platform_ref_set_by_company_fkey;
alter table orders add constraint orders_platform_ref_set_by_company_fkey
  foreign key (platform_ref_set_by, company_id) references users (id, company_id) not valid;
alter table orders drop constraint orders_refunded_by_company_fkey;
alter table orders add constraint orders_refunded_by_company_fkey
  foreign key (refunded_by, company_id) references users (id, company_id) not valid;
alter table orders drop constraint orders_register_session_id_company_fkey;
alter table orders add constraint orders_register_session_id_company_fkey
  foreign key (register_session_id, company_id) references register_sessions (id, company_id) not valid;
alter table orders drop constraint orders_written_off_by_company_fkey;
alter table orders add constraint orders_written_off_by_company_fkey
  foreign key (written_off_by, company_id) references users (id, company_id) on delete restrict not valid;
alter table password_reset_tokens drop constraint password_reset_tokens_user_id_company_fkey;
alter table password_reset_tokens add constraint password_reset_tokens_user_id_company_fkey
  foreign key (user_id, company_id) references users (id, company_id) on delete cascade not valid;
alter table platform_incoming_order_lines drop constraint platform_incoming_order_lines_incoming_order_id_company_fkey;
alter table platform_incoming_order_lines add constraint platform_incoming_order_lines_incoming_order_id_company_fkey
  foreign key (incoming_order_id, company_id) references platform_incoming_orders (id, company_id) on delete cascade not valid;
alter table platform_incoming_order_lines drop constraint platform_incoming_order_lines_parent_line_id_company_fkey;
alter table platform_incoming_order_lines add constraint platform_incoming_order_lines_parent_line_id_company_fkey
  foreign key (parent_line_id, company_id) references platform_incoming_order_lines (id, company_id) on delete cascade not valid;
alter table platform_item_exclusions drop constraint platform_item_exclusions_decided_by_company_fkey;
alter table platform_item_exclusions add constraint platform_item_exclusions_decided_by_company_fkey
  foreign key (decided_by, company_id) references users (id, company_id) not valid;
alter table platform_item_links drop constraint platform_item_links_confirmed_by_company_fkey;
alter table platform_item_links add constraint platform_item_links_confirmed_by_company_fkey
  foreign key (confirmed_by, company_id) references users (id, company_id) on delete set null (confirmed_by) not valid;
alter table platform_item_links drop constraint platform_item_links_connection_id_company_fkey;
alter table platform_item_links add constraint platform_item_links_connection_id_company_fkey
  foreign key (connection_id, company_id) references platform_connections (id, company_id) on delete cascade not valid;
alter table platform_menu_items drop constraint platform_menu_items_read_id_company_fkey;
alter table platform_menu_items add constraint platform_menu_items_read_id_company_fkey
  foreign key (read_id, company_id) references platform_menu_reads (id, company_id) on delete cascade not valid;
alter table platform_menu_reads drop constraint platform_menu_reads_connection_id_company_fkey;
alter table platform_menu_reads add constraint platform_menu_reads_connection_id_company_fkey
  foreign key (connection_id, company_id) references platform_connections (id, company_id) on delete cascade not valid;
alter table platform_price_changes drop constraint platform_price_changes_read_id_company_fkey;
alter table platform_price_changes add constraint platform_price_changes_read_id_company_fkey
  foreign key (read_id, company_id) references platform_menu_reads (id, company_id) on delete cascade not valid;
alter table platform_settlements drop constraint platform_settlements_captured_by_company_fkey;
alter table platform_settlements add constraint platform_settlements_captured_by_company_fkey
  foreign key (captured_by, company_id) references users (id, company_id) not valid;
alter table product_modifier_groups drop constraint product_modifier_groups_group_id_company_fkey;
alter table product_modifier_groups add constraint product_modifier_groups_group_id_company_fkey
  foreign key (group_id, company_id) references modifier_groups (id, company_id) not valid;
alter table product_platform_prices drop constraint product_platform_prices_updated_by_company_fkey;
alter table product_platform_prices add constraint product_platform_prices_updated_by_company_fkey
  foreign key (updated_by, company_id) references users (id, company_id) not valid;
alter table products drop constraint products_category_id_company_fkey;
alter table products add constraint products_category_id_company_fkey
  foreign key (category_id, company_id) references categories (id, company_id) not valid;
alter table products drop constraint products_composition_confirmed_by_company_fkey;
alter table products add constraint products_composition_confirmed_by_company_fkey
  foreign key (composition_confirmed_by, company_id) references users (id, company_id) on delete set null (composition_confirmed_by) not valid;
alter table products drop constraint products_recipe_id_company_fkey;
alter table products add constraint products_recipe_id_company_fkey
  foreign key (recipe_id, company_id) references recipes (id, company_id) not valid;
alter table recipe_items drop constraint recipe_items_ingredient_id_company_fkey;
alter table recipe_items add constraint recipe_items_ingredient_id_company_fkey
  foreign key (ingredient_id, company_id) references ingredients (id, company_id) not valid;
alter table recipe_items drop constraint recipe_items_recipe_id_company_fkey;
alter table recipe_items add constraint recipe_items_recipe_id_company_fkey
  foreign key (recipe_id, company_id) references recipes (id, company_id) on delete cascade not valid;
alter table refresh_tokens drop constraint refresh_tokens_user_id_company_fkey;
alter table refresh_tokens add constraint refresh_tokens_user_id_company_fkey
  foreign key (user_id, company_id) references users (id, company_id) on delete cascade not valid;
alter table register_cash_movements drop constraint register_cash_movements_expense_id_company_fkey;
alter table register_cash_movements add constraint register_cash_movements_expense_id_company_fkey
  foreign key (expense_id, company_id) references expenses (id, company_id) not valid;
alter table register_cash_movements drop constraint register_cash_movements_session_id_company_fkey;
alter table register_cash_movements add constraint register_cash_movements_session_id_company_fkey
  foreign key (session_id, company_id) references register_sessions (id, company_id) not valid;
alter table register_cash_movements drop constraint register_cash_movements_transfer_id_company_fkey;
alter table register_cash_movements add constraint register_cash_movements_transfer_id_company_fkey
  foreign key (transfer_id, company_id) references cash_transfers (id, company_id) not valid;
alter table register_cash_movements drop constraint register_cash_movements_user_id_company_fkey;
alter table register_cash_movements add constraint register_cash_movements_user_id_company_fkey
  foreign key (user_id, company_id) references users (id, company_id) not valid;
alter table register_session_totals drop constraint register_session_totals_payment_method_id_company_fkey;
alter table register_session_totals add constraint register_session_totals_payment_method_id_company_fkey
  foreign key (payment_method_id, company_id) references payment_methods (id, company_id) not valid;
alter table register_session_totals drop constraint register_session_totals_session_id_company_fkey;
alter table register_session_totals add constraint register_session_totals_session_id_company_fkey
  foreign key (session_id, company_id) references register_sessions (id, company_id) on delete cascade not valid;
alter table register_sessions drop constraint register_sessions_closed_by_company_fkey;
alter table register_sessions add constraint register_sessions_closed_by_company_fkey
  foreign key (closed_by, company_id) references users (id, company_id) not valid;
alter table register_sessions drop constraint register_sessions_opened_by_company_fkey;
alter table register_sessions add constraint register_sessions_opened_by_company_fkey
  foreign key (opened_by, company_id) references users (id, company_id) not valid;
alter table register_sessions drop constraint register_sessions_register_id_company_fkey;
alter table register_sessions add constraint register_sessions_register_id_company_fkey
  foreign key (register_id, company_id) references cash_registers (id, company_id) not valid;
alter table session_cash_counts drop constraint session_cash_counts_created_by_company_fkey;
alter table session_cash_counts add constraint session_cash_counts_created_by_company_fkey
  foreign key (created_by, company_id) references users (id, company_id) not valid;
alter table stock_movements drop constraint stock_movements_component_of_product_id_company_fkey;
alter table stock_movements add constraint stock_movements_component_of_product_id_company_fkey
  foreign key (component_of_product_id, company_id) references products (id, company_id) on delete set null (component_of_product_id) not valid;
alter table stock_movements drop constraint stock_movements_expense_id_company_fkey;
alter table stock_movements add constraint stock_movements_expense_id_company_fkey
  foreign key (expense_id, company_id) references expenses (id, company_id) not valid;
alter table stock_movements drop constraint stock_movements_modifier_option_id_company_fkey;
alter table stock_movements add constraint stock_movements_modifier_option_id_company_fkey
  foreign key (modifier_option_id, company_id) references modifier_options (id, company_id) on delete set null (modifier_option_id) not valid;
alter table stock_movements drop constraint stock_movements_order_line_id_company_fkey;
alter table stock_movements add constraint stock_movements_order_line_id_company_fkey
  foreign key (order_line_id, company_id) references order_lines (id, company_id) on delete set null (order_line_id) not valid;
alter table stock_movements drop constraint stock_movements_user_id_company_fkey;
alter table stock_movements add constraint stock_movements_user_id_company_fkey
  foreign key (user_id, company_id) references users (id, company_id) not valid;
alter table stock_out_reports drop constraint stock_out_reports_movement_id_company_fkey;
alter table stock_out_reports add constraint stock_out_reports_movement_id_company_fkey
  foreign key (movement_id, company_id) references stock_movements (id, company_id) not valid;
alter table stock_out_reports drop constraint stock_out_reports_undo_movement_id_company_fkey;
alter table stock_out_reports add constraint stock_out_reports_undo_movement_id_company_fkey
  foreign key (undo_movement_id, company_id) references stock_movements (id, company_id) not valid;
alter table stock_transfers drop constraint stock_transfers_created_by_company_fkey;
alter table stock_transfers add constraint stock_transfers_created_by_company_fkey
  foreign key (created_by, company_id) references users (id, company_id) not valid;
alter table supplier_items drop constraint supplier_items_ingredient_id_company_fkey;
alter table supplier_items add constraint supplier_items_ingredient_id_company_fkey
  foreign key (ingredient_id, company_id) references ingredients (id, company_id) on delete cascade not valid;
alter table supplier_items drop constraint supplier_items_supplier_id_company_fkey;
alter table supplier_items add constraint supplier_items_supplier_id_company_fkey
  foreign key (supplier_id, company_id) references suppliers (id, company_id) on delete cascade not valid;
alter table user_preferences drop constraint user_preferences_user_id_company_fkey;
alter table user_preferences add constraint user_preferences_user_id_company_fkey
  foreign key (user_id, company_id) references users (id, company_id) on delete cascade not valid;
