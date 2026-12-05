-- +goose Up
-- FK POR EMPRESA, PRIMERA SUBIDA (#344). Postgres revisa la integridad referencial saltándose RLS:
-- una FK de una sola columna (products.category_id → categories.id) acepta el id de una fila de OTRA
-- empresa y la fila queda apuntando a un registro ajeno. Cada una gana aquí su gemela compuesta
-- (x_id, company_id) → (id, company_id), con el mismo ON DELETE; la de SET NULL solo pone en null su
-- columna, nunca company_id (Postgres 15+). El company_id de la fila es el de la sesión porque RLS lo
-- exige al escribir, así que la compuesta solo deja apuntar a la misma empresa.
--
-- NOT VALID: frena toda escritura nueva sin revisar las filas viejas, y la API anterior no escribe
-- cruces (los que escribía eran el defecto). El VALIDATE y quitar las FK de una columna van en una
-- subida posterior, cuando una lectura de producción diga cero filas cruzadas (constitución IV).
--
-- La lista salió del catálogo a la 0134 (la misma consulta que TestEveryCompanyFKIncludesCompanyID).
-- Base chica: cada unique se arma en milisegundos. Si una caja tiene una tabla tomada, mejor fallar el
-- despliegue en 3 s que formar fila detrás.
set local lock_timeout = '3s';

-- El padre necesita un unique (id, company_id) para que la compuesta lo referencie.
alter table cash_transfers add constraint cash_transfers_id_company_key unique (id, company_id);
alter table categories add constraint categories_id_company_key unique (id, company_id);
alter table combo_slots add constraint combo_slots_id_company_key unique (id, company_id);
alter table expense_categories add constraint expense_categories_id_company_key unique (id, company_id);
alter table expenses add constraint expenses_id_company_key unique (id, company_id);
alter table modifier_groups add constraint modifier_groups_id_company_key unique (id, company_id);
alter table payment_methods add constraint payment_methods_id_company_key unique (id, company_id);
alter table platform_connections add constraint platform_connections_id_company_key unique (id, company_id);
alter table platform_incoming_order_lines add constraint platform_incoming_order_lines_id_company_key unique (id, company_id);
alter table platform_incoming_orders add constraint platform_incoming_orders_id_company_key unique (id, company_id);
alter table platform_menu_reads add constraint platform_menu_reads_id_company_key unique (id, company_id);
alter table recipes add constraint recipes_id_company_key unique (id, company_id);
alter table register_cash_movements add constraint register_cash_movements_id_company_key unique (id, company_id);
alter table register_sessions add constraint register_sessions_id_company_key unique (id, company_id);
alter table suppliers add constraint suppliers_id_company_key unique (id, company_id);
alter table users add constraint users_id_company_key unique (id, company_id);

alter table business_settings add constraint business_settings_updated_by_company_fkey
  foreign key (updated_by, company_id) references users (id, company_id) not valid;
alter table cash_transfers add constraint cash_transfers_created_by_company_fkey
  foreign key (created_by, company_id) references users (id, company_id) not valid;
alter table cash_transfers add constraint cash_transfers_from_session_id_company_fkey
  foreign key (from_session_id, company_id) references register_sessions (id, company_id) not valid;
alter table cash_transfers add constraint cash_transfers_to_session_id_company_fkey
  foreign key (to_session_id, company_id) references register_sessions (id, company_id) not valid;
alter table categories add constraint categories_parent_id_company_fkey
  foreign key (parent_id, company_id) references categories (id, company_id) not valid;
alter table category_channels add constraint category_channels_category_id_company_fkey
  foreign key (category_id, company_id) references categories (id, company_id) on delete cascade not valid;
alter table category_channels add constraint category_channels_channel_id_company_fkey
  foreign key (channel_id, company_id) references channels (id, company_id) not valid;
alter table combo_slot_products add constraint combo_slot_products_slot_id_company_fkey
  foreign key (slot_id, company_id) references combo_slots (id, company_id) on delete cascade not valid;
alter table expense_items add constraint expense_items_expense_id_company_fkey
  foreign key (expense_id, company_id) references expenses (id, company_id) on delete cascade not valid;
alter table expense_payments add constraint expense_payments_expense_id_company_fkey
  foreign key (expense_id, company_id) references expenses (id, company_id) on delete cascade not valid;
alter table expense_payments add constraint expense_payments_paid_by_company_fkey
  foreign key (paid_by, company_id) references users (id, company_id) not valid;
alter table expense_payments add constraint expense_payments_payment_method_id_company_fkey
  foreign key (payment_method_id, company_id) references payment_methods (id, company_id) not valid;
alter table expense_payments add constraint expense_payments_register_session_id_company_fkey
  foreign key (register_session_id, company_id) references register_sessions (id, company_id) not valid;
alter table expenses add constraint expenses_cancelled_by_company_fkey
  foreign key (cancelled_by, company_id) references users (id, company_id) not valid;
alter table expenses add constraint expenses_category_id_company_fkey
  foreign key (category_id, company_id) references expense_categories (id, company_id) not valid;
alter table expenses add constraint expenses_created_by_company_fkey
  foreign key (created_by, company_id) references users (id, company_id) not valid;
alter table expenses add constraint expenses_paid_by_company_fkey
  foreign key (paid_by, company_id) references users (id, company_id) not valid;
alter table expenses add constraint expenses_supplier_id_company_fkey
  foreign key (supplier_id, company_id) references suppliers (id, company_id) not valid;
alter table ingredient_purchase_formats add constraint ingredient_purchase_formats_ingredient_id_company_fkey
  foreign key (ingredient_id, company_id) references ingredients (id, company_id) on delete cascade not valid;
alter table ingredient_purchase_formats add constraint ingredient_purchase_formats_supplier_id_company_fkey
  foreign key (supplier_id, company_id) references suppliers (id, company_id) not valid;
alter table ingredients add constraint ingredients_composition_confirmed_by_company_fkey
  foreign key (composition_confirmed_by, company_id) references users (id, company_id) on delete set null (composition_confirmed_by) not valid;
alter table ingredients add constraint ingredients_recipe_id_company_fkey
  foreign key (recipe_id, company_id) references recipes (id, company_id) not valid;
alter table ingredients add constraint ingredients_supplier_id_company_fkey
  foreign key (supplier_id, company_id) references suppliers (id, company_id) not valid;
alter table local_item_exclusions add constraint local_item_exclusions_decided_by_company_fkey
  foreign key (decided_by, company_id) references users (id, company_id) not valid;
alter table modifier_option_platform_prices add constraint modifier_option_platform_prices_updated_by_company_fkey
  foreign key (updated_by, company_id) references users (id, company_id) not valid;
alter table modifier_options add constraint modifier_options_composition_confirmed_by_company_fkey
  foreign key (composition_confirmed_by, company_id) references users (id, company_id) on delete set null (composition_confirmed_by) not valid;
alter table modifier_options add constraint modifier_options_group_id_company_fkey
  foreign key (group_id, company_id) references modifier_groups (id, company_id) on delete cascade not valid;
alter table modifier_options add constraint modifier_options_recipe_id_company_fkey
  foreign key (recipe_id, company_id) references recipes (id, company_id) not valid;
alter table order_line_batches add constraint order_line_batches_order_id_company_fkey
  foreign key (order_id, company_id) references orders (id, company_id) on delete cascade not valid;
alter table order_line_modifiers add constraint order_line_modifiers_order_line_id_company_fkey
  foreign key (order_line_id, company_id) references order_lines (id, company_id) on delete cascade not valid;
alter table order_lines add constraint order_lines_cancelled_by_company_fkey
  foreign key (cancelled_by, company_id) references users (id, company_id) not valid;
alter table order_lines add constraint order_lines_order_id_company_fkey
  foreign key (order_id, company_id) references orders (id, company_id) on delete cascade not valid;
alter table order_lines add constraint order_lines_parent_line_id_company_fkey
  foreign key (parent_line_id, company_id) references order_lines (id, company_id) not valid;
alter table order_payments add constraint order_payments_bounced_by_company_fkey
  foreign key (bounced_by, company_id) references users (id, company_id) on delete restrict not valid;
alter table order_payments add constraint order_payments_order_id_company_fkey
  foreign key (order_id, company_id) references orders (id, company_id) not valid;
alter table order_payments add constraint order_payments_payment_method_id_company_fkey
  foreign key (payment_method_id, company_id) references payment_methods (id, company_id) not valid;
alter table order_payments add constraint order_payments_received_by_company_fkey
  foreign key (received_by, company_id) references users (id, company_id) not valid;
alter table order_payments add constraint order_payments_register_session_id_company_fkey
  foreign key (register_session_id, company_id) references register_sessions (id, company_id) not valid;
alter table order_refunds add constraint order_refunds_cash_movement_id_company_fkey
  foreign key (cash_movement_id, company_id) references register_cash_movements (id, company_id) on delete set null (cash_movement_id) not valid;
alter table order_refunds add constraint order_refunds_order_id_company_fkey
  foreign key (order_id, company_id) references orders (id, company_id) on delete cascade not valid;
alter table order_refunds add constraint order_refunds_order_line_id_company_fkey
  foreign key (order_line_id, company_id) references order_lines (id, company_id) on delete restrict not valid;
alter table order_refunds add constraint order_refunds_payment_method_id_company_fkey
  foreign key (payment_method_id, company_id) references payment_methods (id, company_id) not valid;
alter table order_refunds add constraint order_refunds_refunded_by_company_fkey
  foreign key (refunded_by, company_id) references users (id, company_id) not valid;
alter table orders add constraint orders_cancelled_by_company_fkey
  foreign key (cancelled_by, company_id) references users (id, company_id) not valid;
alter table orders add constraint orders_discount_set_by_company_fkey
  foreign key (discount_set_by, company_id) references users (id, company_id) not valid;
alter table orders add constraint orders_opened_by_company_fkey
  foreign key (opened_by, company_id) references users (id, company_id) not valid;
alter table orders add constraint orders_platform_ref_set_by_company_fkey
  foreign key (platform_ref_set_by, company_id) references users (id, company_id) not valid;
alter table orders add constraint orders_refunded_by_company_fkey
  foreign key (refunded_by, company_id) references users (id, company_id) not valid;
alter table orders add constraint orders_register_session_id_company_fkey
  foreign key (register_session_id, company_id) references register_sessions (id, company_id) not valid;
alter table orders add constraint orders_written_off_by_company_fkey
  foreign key (written_off_by, company_id) references users (id, company_id) on delete restrict not valid;
alter table password_reset_tokens add constraint password_reset_tokens_user_id_company_fkey
  foreign key (user_id, company_id) references users (id, company_id) on delete cascade not valid;
alter table platform_incoming_order_lines add constraint platform_incoming_order_lines_incoming_order_id_company_fkey
  foreign key (incoming_order_id, company_id) references platform_incoming_orders (id, company_id) on delete cascade not valid;
alter table platform_incoming_order_lines add constraint platform_incoming_order_lines_parent_line_id_company_fkey
  foreign key (parent_line_id, company_id) references platform_incoming_order_lines (id, company_id) on delete cascade not valid;
alter table platform_item_exclusions add constraint platform_item_exclusions_decided_by_company_fkey
  foreign key (decided_by, company_id) references users (id, company_id) not valid;
alter table platform_item_links add constraint platform_item_links_confirmed_by_company_fkey
  foreign key (confirmed_by, company_id) references users (id, company_id) on delete set null (confirmed_by) not valid;
alter table platform_item_links add constraint platform_item_links_connection_id_company_fkey
  foreign key (connection_id, company_id) references platform_connections (id, company_id) on delete cascade not valid;
alter table platform_menu_items add constraint platform_menu_items_read_id_company_fkey
  foreign key (read_id, company_id) references platform_menu_reads (id, company_id) on delete cascade not valid;
alter table platform_menu_reads add constraint platform_menu_reads_connection_id_company_fkey
  foreign key (connection_id, company_id) references platform_connections (id, company_id) on delete cascade not valid;
alter table platform_price_changes add constraint platform_price_changes_read_id_company_fkey
  foreign key (read_id, company_id) references platform_menu_reads (id, company_id) on delete cascade not valid;
alter table platform_settlements add constraint platform_settlements_captured_by_company_fkey
  foreign key (captured_by, company_id) references users (id, company_id) not valid;
alter table product_modifier_groups add constraint product_modifier_groups_group_id_company_fkey
  foreign key (group_id, company_id) references modifier_groups (id, company_id) not valid;
alter table product_platform_prices add constraint product_platform_prices_updated_by_company_fkey
  foreign key (updated_by, company_id) references users (id, company_id) not valid;
alter table products add constraint products_category_id_company_fkey
  foreign key (category_id, company_id) references categories (id, company_id) not valid;
alter table products add constraint products_composition_confirmed_by_company_fkey
  foreign key (composition_confirmed_by, company_id) references users (id, company_id) on delete set null (composition_confirmed_by) not valid;
alter table products add constraint products_recipe_id_company_fkey
  foreign key (recipe_id, company_id) references recipes (id, company_id) not valid;
alter table recipe_items add constraint recipe_items_ingredient_id_company_fkey
  foreign key (ingredient_id, company_id) references ingredients (id, company_id) not valid;
alter table recipe_items add constraint recipe_items_recipe_id_company_fkey
  foreign key (recipe_id, company_id) references recipes (id, company_id) on delete cascade not valid;
alter table refresh_tokens add constraint refresh_tokens_user_id_company_fkey
  foreign key (user_id, company_id) references users (id, company_id) on delete cascade not valid;
alter table register_cash_movements add constraint register_cash_movements_expense_id_company_fkey
  foreign key (expense_id, company_id) references expenses (id, company_id) not valid;
alter table register_cash_movements add constraint register_cash_movements_session_id_company_fkey
  foreign key (session_id, company_id) references register_sessions (id, company_id) not valid;
alter table register_cash_movements add constraint register_cash_movements_transfer_id_company_fkey
  foreign key (transfer_id, company_id) references cash_transfers (id, company_id) not valid;
alter table register_cash_movements add constraint register_cash_movements_user_id_company_fkey
  foreign key (user_id, company_id) references users (id, company_id) not valid;
alter table register_session_totals add constraint register_session_totals_payment_method_id_company_fkey
  foreign key (payment_method_id, company_id) references payment_methods (id, company_id) not valid;
alter table register_session_totals add constraint register_session_totals_session_id_company_fkey
  foreign key (session_id, company_id) references register_sessions (id, company_id) on delete cascade not valid;
alter table register_sessions add constraint register_sessions_closed_by_company_fkey
  foreign key (closed_by, company_id) references users (id, company_id) not valid;
alter table register_sessions add constraint register_sessions_opened_by_company_fkey
  foreign key (opened_by, company_id) references users (id, company_id) not valid;
alter table register_sessions add constraint register_sessions_register_id_company_fkey
  foreign key (register_id, company_id) references cash_registers (id, company_id) not valid;
alter table session_cash_counts add constraint session_cash_counts_created_by_company_fkey
  foreign key (created_by, company_id) references users (id, company_id) not valid;
alter table stock_movements add constraint stock_movements_component_of_product_id_company_fkey
  foreign key (component_of_product_id, company_id) references products (id, company_id) on delete set null (component_of_product_id) not valid;
alter table stock_movements add constraint stock_movements_expense_id_company_fkey
  foreign key (expense_id, company_id) references expenses (id, company_id) not valid;
alter table stock_movements add constraint stock_movements_modifier_option_id_company_fkey
  foreign key (modifier_option_id, company_id) references modifier_options (id, company_id) on delete set null (modifier_option_id) not valid;
alter table stock_movements add constraint stock_movements_order_line_id_company_fkey
  foreign key (order_line_id, company_id) references order_lines (id, company_id) on delete set null (order_line_id) not valid;
alter table stock_movements add constraint stock_movements_user_id_company_fkey
  foreign key (user_id, company_id) references users (id, company_id) not valid;
alter table stock_out_reports add constraint stock_out_reports_movement_id_company_fkey
  foreign key (movement_id, company_id) references stock_movements (id, company_id) not valid;
alter table stock_out_reports add constraint stock_out_reports_undo_movement_id_company_fkey
  foreign key (undo_movement_id, company_id) references stock_movements (id, company_id) not valid;
alter table stock_transfers add constraint stock_transfers_created_by_company_fkey
  foreign key (created_by, company_id) references users (id, company_id) not valid;
alter table supplier_items add constraint supplier_items_ingredient_id_company_fkey
  foreign key (ingredient_id, company_id) references ingredients (id, company_id) on delete cascade not valid;
alter table supplier_items add constraint supplier_items_supplier_id_company_fkey
  foreign key (supplier_id, company_id) references suppliers (id, company_id) on delete cascade not valid;
alter table user_preferences add constraint user_preferences_user_id_company_fkey
  foreign key (user_id, company_id) references users (id, company_id) on delete cascade not valid;

-- +goose Down
set local lock_timeout = '3s';
alter table business_settings drop constraint business_settings_updated_by_company_fkey;
alter table cash_transfers drop constraint cash_transfers_created_by_company_fkey;
alter table cash_transfers drop constraint cash_transfers_from_session_id_company_fkey;
alter table cash_transfers drop constraint cash_transfers_to_session_id_company_fkey;
alter table categories drop constraint categories_parent_id_company_fkey;
alter table category_channels drop constraint category_channels_category_id_company_fkey;
alter table category_channels drop constraint category_channels_channel_id_company_fkey;
alter table combo_slot_products drop constraint combo_slot_products_slot_id_company_fkey;
alter table expense_items drop constraint expense_items_expense_id_company_fkey;
alter table expense_payments drop constraint expense_payments_expense_id_company_fkey;
alter table expense_payments drop constraint expense_payments_paid_by_company_fkey;
alter table expense_payments drop constraint expense_payments_payment_method_id_company_fkey;
alter table expense_payments drop constraint expense_payments_register_session_id_company_fkey;
alter table expenses drop constraint expenses_cancelled_by_company_fkey;
alter table expenses drop constraint expenses_category_id_company_fkey;
alter table expenses drop constraint expenses_created_by_company_fkey;
alter table expenses drop constraint expenses_paid_by_company_fkey;
alter table expenses drop constraint expenses_supplier_id_company_fkey;
alter table ingredient_purchase_formats drop constraint ingredient_purchase_formats_ingredient_id_company_fkey;
alter table ingredient_purchase_formats drop constraint ingredient_purchase_formats_supplier_id_company_fkey;
alter table ingredients drop constraint ingredients_composition_confirmed_by_company_fkey;
alter table ingredients drop constraint ingredients_recipe_id_company_fkey;
alter table ingredients drop constraint ingredients_supplier_id_company_fkey;
alter table local_item_exclusions drop constraint local_item_exclusions_decided_by_company_fkey;
alter table modifier_option_platform_prices drop constraint modifier_option_platform_prices_updated_by_company_fkey;
alter table modifier_options drop constraint modifier_options_composition_confirmed_by_company_fkey;
alter table modifier_options drop constraint modifier_options_group_id_company_fkey;
alter table modifier_options drop constraint modifier_options_recipe_id_company_fkey;
alter table order_line_batches drop constraint order_line_batches_order_id_company_fkey;
alter table order_line_modifiers drop constraint order_line_modifiers_order_line_id_company_fkey;
alter table order_lines drop constraint order_lines_cancelled_by_company_fkey;
alter table order_lines drop constraint order_lines_order_id_company_fkey;
alter table order_lines drop constraint order_lines_parent_line_id_company_fkey;
alter table order_payments drop constraint order_payments_bounced_by_company_fkey;
alter table order_payments drop constraint order_payments_order_id_company_fkey;
alter table order_payments drop constraint order_payments_payment_method_id_company_fkey;
alter table order_payments drop constraint order_payments_received_by_company_fkey;
alter table order_payments drop constraint order_payments_register_session_id_company_fkey;
alter table order_refunds drop constraint order_refunds_cash_movement_id_company_fkey;
alter table order_refunds drop constraint order_refunds_order_id_company_fkey;
alter table order_refunds drop constraint order_refunds_order_line_id_company_fkey;
alter table order_refunds drop constraint order_refunds_payment_method_id_company_fkey;
alter table order_refunds drop constraint order_refunds_refunded_by_company_fkey;
alter table orders drop constraint orders_cancelled_by_company_fkey;
alter table orders drop constraint orders_discount_set_by_company_fkey;
alter table orders drop constraint orders_opened_by_company_fkey;
alter table orders drop constraint orders_platform_ref_set_by_company_fkey;
alter table orders drop constraint orders_refunded_by_company_fkey;
alter table orders drop constraint orders_register_session_id_company_fkey;
alter table orders drop constraint orders_written_off_by_company_fkey;
alter table password_reset_tokens drop constraint password_reset_tokens_user_id_company_fkey;
alter table platform_incoming_order_lines drop constraint platform_incoming_order_lines_incoming_order_id_company_fkey;
alter table platform_incoming_order_lines drop constraint platform_incoming_order_lines_parent_line_id_company_fkey;
alter table platform_item_exclusions drop constraint platform_item_exclusions_decided_by_company_fkey;
alter table platform_item_links drop constraint platform_item_links_confirmed_by_company_fkey;
alter table platform_item_links drop constraint platform_item_links_connection_id_company_fkey;
alter table platform_menu_items drop constraint platform_menu_items_read_id_company_fkey;
alter table platform_menu_reads drop constraint platform_menu_reads_connection_id_company_fkey;
alter table platform_price_changes drop constraint platform_price_changes_read_id_company_fkey;
alter table platform_settlements drop constraint platform_settlements_captured_by_company_fkey;
alter table product_modifier_groups drop constraint product_modifier_groups_group_id_company_fkey;
alter table product_platform_prices drop constraint product_platform_prices_updated_by_company_fkey;
alter table products drop constraint products_category_id_company_fkey;
alter table products drop constraint products_composition_confirmed_by_company_fkey;
alter table products drop constraint products_recipe_id_company_fkey;
alter table recipe_items drop constraint recipe_items_ingredient_id_company_fkey;
alter table recipe_items drop constraint recipe_items_recipe_id_company_fkey;
alter table refresh_tokens drop constraint refresh_tokens_user_id_company_fkey;
alter table register_cash_movements drop constraint register_cash_movements_expense_id_company_fkey;
alter table register_cash_movements drop constraint register_cash_movements_session_id_company_fkey;
alter table register_cash_movements drop constraint register_cash_movements_transfer_id_company_fkey;
alter table register_cash_movements drop constraint register_cash_movements_user_id_company_fkey;
alter table register_session_totals drop constraint register_session_totals_payment_method_id_company_fkey;
alter table register_session_totals drop constraint register_session_totals_session_id_company_fkey;
alter table register_sessions drop constraint register_sessions_closed_by_company_fkey;
alter table register_sessions drop constraint register_sessions_opened_by_company_fkey;
alter table register_sessions drop constraint register_sessions_register_id_company_fkey;
alter table session_cash_counts drop constraint session_cash_counts_created_by_company_fkey;
alter table stock_movements drop constraint stock_movements_component_of_product_id_company_fkey;
alter table stock_movements drop constraint stock_movements_expense_id_company_fkey;
alter table stock_movements drop constraint stock_movements_modifier_option_id_company_fkey;
alter table stock_movements drop constraint stock_movements_order_line_id_company_fkey;
alter table stock_movements drop constraint stock_movements_user_id_company_fkey;
alter table stock_out_reports drop constraint stock_out_reports_movement_id_company_fkey;
alter table stock_out_reports drop constraint stock_out_reports_undo_movement_id_company_fkey;
alter table stock_transfers drop constraint stock_transfers_created_by_company_fkey;
alter table supplier_items drop constraint supplier_items_ingredient_id_company_fkey;
alter table supplier_items drop constraint supplier_items_supplier_id_company_fkey;
alter table user_preferences drop constraint user_preferences_user_id_company_fkey;

alter table cash_transfers drop constraint cash_transfers_id_company_key;
alter table categories drop constraint categories_id_company_key;
alter table combo_slots drop constraint combo_slots_id_company_key;
alter table expense_categories drop constraint expense_categories_id_company_key;
alter table expenses drop constraint expenses_id_company_key;
alter table modifier_groups drop constraint modifier_groups_id_company_key;
alter table payment_methods drop constraint payment_methods_id_company_key;
alter table platform_connections drop constraint platform_connections_id_company_key;
alter table platform_incoming_order_lines drop constraint platform_incoming_order_lines_id_company_key;
alter table platform_incoming_orders drop constraint platform_incoming_orders_id_company_key;
alter table platform_menu_reads drop constraint platform_menu_reads_id_company_key;
alter table recipes drop constraint recipes_id_company_key;
alter table register_cash_movements drop constraint register_cash_movements_id_company_key;
alter table register_sessions drop constraint register_sessions_id_company_key;
alter table suppliers drop constraint suppliers_id_company_key;
alter table users drop constraint users_id_company_key;
