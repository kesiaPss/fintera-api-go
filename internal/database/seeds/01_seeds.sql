-- Seed Data for FinteraAPI
-- Password for all users: "password123"
--
-- IDEMPOTENT: Safe to run on every deployment. Uses ON CONFLICT / WHERE NOT EXISTS
-- so existing data is never duplicated.
--
-- FEATURE FLAGS: the admin bootstrap account below is always inserted; every
-- other section (demo sellers, clients, projects, lots, contracts, payment
-- instructions, notifications) is gated behind the SEED_DEMO_DATA flag that
-- `make seed` passes to psql (default 0 = demo data is NOT inserted).
-- See docs/guides/development.md.

-- ============================================
-- 1. ADMIN BOOTSTRAP (always inserted)
-- ============================================

INSERT INTO users (email, encrypted_password, role, full_name, phone, identity, rtn, credit_score, confirmed_at, status, created_at, updated_at)
VALUES ('admin@example.com', '$2a$10$fztkch9sFwGAczx1lOpDBeDGqgR//wM.WcHKp08mA3OC1Db9ufW9i', 'admin', 'Administrador', '+50431848112', '0000000000000', '00000000000000', 100, NOW(), 'active', NOW(), NOW())
ON CONFLICT (email) DO NOTHING;

-- ============================================
-- DEMO DATA (only inserted when SEED_DEMO_DATA=1)
-- ============================================

\if :seed_demo_data

-- ============================================
-- 2. DEMO USERS (sellers and clients)
-- ============================================

INSERT INTO users (email, encrypted_password, role, full_name, phone, identity, rtn, credit_score, confirmed_at, status, created_at, updated_at)
VALUES
('vendedor@example.com', '$2a$10$fztkch9sFwGAczx1lOpDBeDGqgR//wM.WcHKp08mA3OC1Db9ufW9i', 'seller', 'Juan Perez', '+50498586221', '0506199100444', '05061991004441', 85, NOW(), 'active', NOW(), NOW()),
('cristofer@gmail.com', '$2a$10$fztkch9sFwGAczx1lOpDBeDGqgR//wM.WcHKp08mA3OC1Db9ufW9i', 'seller', 'Cristofer Hernandez', '7863346828', '0412199500777', '04121995007771', 92, NOW(), 'active', NOW(), NOW()),
('alexander.ramos@example.com', '$2a$10$fztkch9sFwGAczx1lOpDBeDGqgR//wM.WcHKp08mA3OC1Db9ufW9i', 'user', 'Alexander Ramos', '98765432', '0304199200567', '03041992005671', 88, NOW(), 'active', NOW(), NOW()),
('milton@example.com', '$2a$10$fztkch9sFwGAczx1lOpDBeDGqgR//wM.WcHKp08mA3OC1Db9ufW9i', 'user', 'Milton Suazo', '31848112', '0612199000234', '06121990002341', 82, NOW(), 'active', NOW(), NOW()),
('antonio.perez@gmail.com', '$2a$10$fztkch9sFwGAczx1lOpDBeDGqgR//wM.WcHKp08mA3OC1Db9ufW9i', 'user', 'Antonio Perez Martinez', '318481123', '0801198500123', '08011985001231', 75, NOW(), 'active', NOW(), NOW())
ON CONFLICT (email) DO NOTHING;

-- ============================================
-- 2. PROJECTS (idempotent: insert only if guid does not exist)
-- ============================================

INSERT INTO projects (name, description, project_type, address, city, code, lot_count, price_per_square_unit, interest_rate, guid, commission_rate, measurement_unit, is_published, created_at, updated_at)
SELECT 'Portal Mar de Plata', 'Proyecto residencial frente al mar en Colonia Costarica, Omoa.', 'residential', 'Colonia Costarica, Omoa', 'Omoa', 'PMP-2025', 5, 2500.00, 5.00, 'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11', 5.00, 'm2', TRUE, NOW(), NOW()
WHERE NOT EXISTS (SELECT 1 FROM projects WHERE guid = 'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11');

INSERT INTO projects (name, description, project_type, address, city, code, lot_count, price_per_square_unit, interest_rate, guid, commission_rate, measurement_unit, is_published, created_at, updated_at)
SELECT 'Ciudad Jaguar', 'Residencial exclusivo en Cieneguita, Puerto Cortes.', 'residential', 'Cieneguita, Puerto Cortes, Honduras', 'Puerto Cortés', 'CJ-2025', 5, 2500.00, 5.00, 'b1ffcd88-8d0a-3ff7-aa5c-5cc8bd270b22', 5.00, 'm2', TRUE, NOW(), NOW()
WHERE NOT EXISTS (SELECT 1 FROM projects WHERE guid = 'b1ffcd88-8d0a-3ff7-aa5c-5cc8bd270b22');

-- ============================================
-- 3. LOTS
-- ============================================

-- Portal Mar de Plata lots
WITH p AS (SELECT id FROM projects WHERE name = 'Portal Mar de Plata' LIMIT 1)
INSERT INTO lots (project_id, name, length, width, price, status, guid, created_at, updated_at)
SELECT p.id, 'Lote ' || i, 20.00, 15.00, 750000.00, 
       CASE WHEN i = 1 THEN 'fully_paid' WHEN i = 2 THEN 'reserved' ELSE 'available' END,
       gen_random_uuid()::text, NOW(), NOW()
FROM p, generate_series(1, 5) i
WHERE NOT EXISTS (SELECT 1 FROM lots l WHERE l.name = 'Lote ' || i AND l.project_id = p.id);

-- Ciudad Jaguar lots  
WITH p AS (SELECT id FROM projects WHERE name = 'Ciudad Jaguar' LIMIT 1)
INSERT INTO lots (project_id, name, length, width, price, status, guid, created_at, updated_at)
SELECT p.id, 'Lote ' || (i + 10), 25.00, 18.00, 1125000.00,
       CASE WHEN i = 1 THEN 'financed' ELSE 'available' END,
       gen_random_uuid()::text, NOW(), NOW()
FROM p, generate_series(1, 5) i
WHERE NOT EXISTS (SELECT 1 FROM lots l WHERE l.name = 'Lote ' || (i + 10) AND l.project_id = p.id);

-- ============================================
-- 4. CONTRACTS WITH PAYMENT SCHEDULES & LEDGER
-- ============================================

-- Contract 1: Alexander Ramos - APPROVED, with ongoing payments
DO $$
DECLARE
    v_contract_id BIGINT;
    v_lot_id BIGINT;
    v_user_id BIGINT;
    v_seller_id BIGINT;
    v_amount NUMERIC := 1125000.00;
    v_reserve NUMERIC := 50000.00;
    v_down NUMERIC := 250000.00;
    v_balance NUMERIC;
    v_monthly NUMERIC;
    v_approved_date TIMESTAMP := NOW() - INTERVAL '3 months';
BEGIN
    -- Get IDs
    SELECT id INTO v_lot_id FROM lots WHERE name = 'Lote 11' LIMIT 1;
    SELECT id INTO v_user_id FROM users WHERE email = 'alexander.ramos@example.com' LIMIT 1;
    SELECT id INTO v_seller_id FROM users WHERE email = 'cristofer@gmail.com' LIMIT 1;
    
    -- Check if contract already exists
    SELECT id INTO v_contract_id FROM contracts WHERE lot_id = v_lot_id AND applicant_user_id = v_user_id LIMIT 1;

    IF v_contract_id IS NULL THEN
        -- Create contract
        INSERT INTO contracts (lot_id, creator_id, applicant_user_id, seller_id, payment_term, financing_type, reserve_amount, down_payment, 
                              status, currency, amount, balance, approved_at, active, guid, created_at, updated_at)
        VALUES (v_lot_id, v_seller_id, v_user_id, v_seller_id, 24, 'direct', v_reserve, v_down, 
                'approved', 'HNL', v_amount, 0, v_approved_date, TRUE, gen_random_uuid()::text, v_approved_date, NOW())
        RETURNING id INTO v_contract_id;
        
        -- Initial ledger entry
        INSERT INTO contract_ledger_entries (contract_id, amount, description, entry_type, entry_date, created_at, updated_at)
        VALUES (v_contract_id, -v_amount, 'Monto Inicial del Contrato', 'initial', v_approved_date, v_approved_date, v_approved_date);
        
        -- Reserve payment ledger
        INSERT INTO contract_ledger_entries (contract_id, amount, description, entry_type, entry_date, created_at, updated_at)
        VALUES (v_contract_id, v_reserve, 'Pago de Reserva', 'reservation', v_approved_date, v_approved_date, v_approved_date);
        
        -- Down payment ledger
        INSERT INTO contract_ledger_entries (contract_id, amount, description, entry_type, entry_date, created_at, updated_at)
        VALUES (v_contract_id, v_down, 'Prima/Enganche', 'down_payment', v_approved_date, v_approved_date, v_approved_date);
        
        -- Calculate monthly payment
        v_monthly := (v_amount - v_reserve - v_down) / 24.0;
        
        -- Payment 1: Reserve (PAID)
        INSERT INTO payments (contract_id, amount, paid_amount, due_date, payment_date, status, payment_type, description, approved_at, created_at, updated_at)
        VALUES (
            v_contract_id,
            v_reserve,
            v_reserve,
            v_approved_date,
            v_approved_date,
            'paid',
            'reservation',
            'Pago de Reserva',
            v_approved_date,
            NOW(), NOW()
        );
        
        -- Payment 2: Down Payment (PAID)
        INSERT INTO payments (contract_id, amount, paid_amount, due_date, payment_date, status, payment_type, description, approved_at, created_at, updated_at)
        VALUES (
            v_contract_id,
            v_down,
            v_down,
            v_approved_date + INTERVAL '7 days',
            v_approved_date + INTERVAL '7 days',
            'paid',
            'down_payment',
            'Prima/Enganche',
            v_approved_date + INTERVAL '7 days',
            NOW(), NOW()
        );
        
        -- Payments 3-26: Monthly installments (first 3 paid, rest pending)
        FOR i IN 1..24 LOOP
            INSERT INTO payments (contract_id, amount, paid_amount, due_date, payment_date, status, payment_type, description, approved_at, created_at, updated_at)
            VALUES (
                v_contract_id,
                v_monthly,
                CASE WHEN i <= 3 THEN v_monthly ELSE 0 END,
                v_approved_date + (i || ' months')::INTERVAL,
                CASE WHEN i <= 3 THEN v_approved_date + (i || ' months')::INTERVAL ELSE NULL END,
                CASE WHEN i <= 3 THEN 'paid' ELSE 'pending' END,
                'installment',
                'Cuota Mensual #' || i,
                CASE WHEN i <= 3 THEN v_approved_date + (i || ' months')::INTERVAL ELSE NULL END,
                NOW(), NOW()
            );
            
            -- Ledger for paid installments
            IF i <= 3 THEN
                INSERT INTO contract_ledger_entries (contract_id, amount, description, entry_type, entry_date, created_at, updated_at)
                VALUES (v_contract_id, v_monthly, 'Pago Cuota #' || i, 'payment', 
                       v_approved_date + (i || ' months')::INTERVAL,
                       v_approved_date + (i || ' months')::INTERVAL, 
                       v_approved_date + (i || ' months')::INTERVAL);
            END IF;
        END LOOP;
        
        -- Calculate final balance: -amount + reserve + down_payment + (3 monthly payments) (debt is negative)
        -- Logic matches ContractService: Balance starts at -Amount and increases with payments
        v_balance := -v_amount + v_reserve + v_down + (v_monthly * 3);
        
        -- Update contract balance
        UPDATE contracts SET balance = v_balance WHERE id = v_contract_id;
    END IF;
END $$;

-- Contract 2: Milton Suazo - CLOSED (fully paid, balance = 0)
DO $$
DECLARE
    v_contract_id BIGINT;
    v_lot_id BIGINT;
    v_user_id BIGINT;
    v_seller_id BIGINT;
    v_amount NUMERIC := 750000.00;
    v_reserve NUMERIC := 50000.00;
    v_down NUMERIC := 150000.00;
    v_monthly NUMERIC;
    v_approved_date TIMESTAMP := NOW() - INTERVAL '14 months';
    v_closed_date TIMESTAMP := NOW() - INTERVAL '2 months';
BEGIN
    SELECT id INTO v_lot_id FROM lots WHERE name = 'Lote 1' LIMIT 1;
    SELECT id INTO v_user_id FROM users WHERE email = 'milton@example.com' LIMIT 1;
    SELECT id INTO v_seller_id FROM users WHERE email = 'vendedor@example.com' LIMIT 1;
    
    -- Check if contract already exists
    SELECT id INTO v_contract_id FROM contracts WHERE lot_id = v_lot_id AND applicant_user_id = v_user_id LIMIT 1;

    IF v_contract_id IS NULL THEN
        -- Create contract WITH balance = 0 and status = closed
        INSERT INTO contracts (lot_id, creator_id, applicant_user_id, seller_id, payment_term, financing_type, reserve_amount, down_payment,
                              status, currency, amount, balance, approved_at, active, closed_at, guid, created_at, updated_at)
        VALUES (v_lot_id, v_seller_id, v_user_id, v_seller_id, 12, 'direct', v_reserve, v_down,
                'closed', 'HNL', v_amount, 0, v_approved_date, FALSE, v_closed_date, gen_random_uuid()::text, v_approved_date, NOW())
        RETURNING id INTO v_contract_id;
        
        -- Initial ledger
        INSERT INTO contract_ledger_entries (contract_id, amount, description, entry_type, entry_date, created_at, updated_at)
        VALUES (v_contract_id, -v_amount, 'Monto Inicial del Contrato', 'initial', v_approved_date, v_approved_date, v_approved_date);
        
        -- Reserve & down payment ledgers
        INSERT INTO contract_ledger_entries (contract_id, amount, description, entry_type, entry_date, created_at, updated_at)
        VALUES
            (v_contract_id, v_reserve, 'Pago de Reserva', 'reservation', v_approved_date, v_approved_date, v_approved_date),
            (v_contract_id, v_down, 'Prima/Enganche', 'down_payment', v_approved_date, v_approved_date, v_approved_date);

        -- Payment 1: Reserve (PAID)
        INSERT INTO payments (contract_id, amount, paid_amount, due_date, payment_date, status, payment_type, description, approved_at, created_at, updated_at)
        VALUES (
            v_contract_id,
            v_reserve,
            v_reserve,
            v_approved_date,
            v_approved_date,
            'paid',
            'reservation',
            'Pago de Reserva',
            v_approved_date,
            NOW(), NOW()
        );
        
        -- Payment 2: Down Payment (PAID)
        INSERT INTO payments (contract_id, amount, paid_amount, due_date, payment_date, status, payment_type, description, approved_at, created_at, updated_at)
        VALUES (
            v_contract_id,
            v_down,
            v_down,
            v_approved_date + INTERVAL '7 days',
            v_approved_date + INTERVAL '7 days',
            'paid',
            'down_payment',
            'Prima/Enganche',
            v_approved_date + INTERVAL '7 days',
            NOW(), NOW()
        );
        
        v_monthly := FLOOR((v_amount - v_reserve - v_down) / 12.0);
        
        -- All 12 payments PAID
        FOR i IN 1..12 LOOP
            DECLARE
                v_payment_amount NUMERIC;
            BEGIN
                -- First payment gets the remainder to avoid cents in others
                IF i = 1 THEN
                     v_payment_amount := (v_amount - v_reserve - v_down) - (v_monthly * 11);
                ELSE
                     v_payment_amount := v_monthly;
                END IF;
                
                INSERT INTO payments (contract_id, amount, paid_amount, due_date, payment_date, status, payment_type, description, approved_at, created_at, updated_at)
                VALUES (
                    v_contract_id,
                    v_payment_amount,
                    v_payment_amount,
                    v_approved_date + (i || ' months')::INTERVAL,
                    v_approved_date + (i || ' months')::INTERVAL,
                    'paid',
                    'installment',
                    'Cuota Mensual #' || i,
                    v_approved_date + (i || ' months')::INTERVAL,
                    NOW(), NOW()
                );
                
                INSERT INTO contract_ledger_entries (contract_id, amount, description, entry_type, entry_date, created_at, updated_at)
                VALUES (v_contract_id, v_payment_amount, 'Pago Cuota #' || i, 'payment',
                       v_approved_date + (i || ' months')::INTERVAL,
                       v_approved_date + (i || ' months')::INTERVAL,
                       v_approved_date + (i || ' months')::INTERVAL);
            END;
        END LOOP;
    END IF;
END $$;

-- Contract 3: Antonio Perez - PENDING (no payments yet)
DO $$
DECLARE
    v_contract_id BIGINT;
    v_lot_id BIGINT;
    v_user_id BIGINT;
    v_seller_id BIGINT;
    v_amount NUMERIC := 750000.00;
BEGIN
    SELECT id INTO v_lot_id FROM lots WHERE name = 'Lote 2' LIMIT 1;
    SELECT id INTO v_user_id FROM users WHERE email = 'antonio.perez@gmail.com' LIMIT 1;
    SELECT id INTO v_seller_id FROM users WHERE email = 'vendedor@example.com' LIMIT 1;
    
    -- Check if contract already exists
    SELECT id INTO v_contract_id FROM contracts WHERE lot_id = v_lot_id AND applicant_user_id = v_user_id LIMIT 1;

    IF v_contract_id IS NULL THEN
        -- Initial balance is negative total amount (debt)
        INSERT INTO contracts (lot_id, applicant_user_id, seller_id, payment_term, financing_type, reserve_amount, down_payment,
                              max_payment_date, bank_name, bank_credit_status,
                              status, currency, amount, balance, guid, created_at, updated_at)
        VALUES (v_lot_id, v_user_id, v_seller_id, 18, 'bank', 50000.00, 100000.00,
                (NOW() + INTERVAL '90 days')::date, 'Banco Atlántida', 'pre_qualified',
                'pending', 'HNL', v_amount, -v_amount, gen_random_uuid()::text, NOW() - INTERVAL '5 days', NOW())
        RETURNING id INTO v_contract_id;
        
        -- No payments or ledger entries for pending contracts
    END IF;
END $$;

-- ============================================
-- 5. PROJECT PAYMENT INSTRUCTIONS
-- ============================================

INSERT INTO project_payment_instructions (project_id, bank_name, beneficiary_name, account_number, account_type, notes, position, created_at, updated_at)
SELECT p.id, 'BAC Credomatic', 'Fintera Inversiones Inmobiliarias S.A.', '741-209-4321', 'checking',
       'Indica en la referencia el número de lote y tu nombre completo.', 0, NOW(), NOW()
FROM projects p
WHERE p.guid = 'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11'
  AND NOT EXISTS (
      SELECT 1 FROM project_payment_instructions i
      WHERE i.project_id = p.id AND i.account_number = '741-209-4321'
  );

INSERT INTO project_payment_instructions (project_id, bank_name, beneficiary_name, account_number, account_type, notes, position, created_at, updated_at)
SELECT p.id, 'Banco Atlántida', 'Fintera Inversiones Inmobiliarias S.A.', '110-020-9876', 'savings',
       'Transferencias ACH o depósito directo en ventanilla.', 1, NOW(), NOW()
FROM projects p
WHERE p.guid = 'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11'
  AND NOT EXISTS (
      SELECT 1 FROM project_payment_instructions i
      WHERE i.project_id = p.id AND i.account_number = '110-020-9876'
  );

INSERT INTO project_payment_instructions (project_id, bank_name, beneficiary_name, account_number, account_type, notes, position, created_at, updated_at)
SELECT p.id, 'Banco Ficohsa', 'Fintera Inversiones Inmobiliarias S.A.', '220-330-4455', 'checking',
       'Usa el número de lote como concepto de la transferencia.', 0, NOW(), NOW()
FROM projects p
WHERE p.guid = 'b1ffcd88-8d0a-3ff7-aa5c-5cc8bd270b22'
  AND NOT EXISTS (
      SELECT 1 FROM project_payment_instructions i
      WHERE i.project_id = p.id AND i.account_number = '220-330-4455'
  );

-- ============================================
-- 6. NOTIFICATIONS
-- ============================================

INSERT INTO notifications (user_id, title, message, notification_type, created_at, updated_at)
SELECT 
    (SELECT id FROM users WHERE role = 'admin' LIMIT 1),
    'Nueva solicitud de contrato',
    'Antonio Perez Martinez ha solicitado un contrato',
    'contract_pending',
    NOW() - INTERVAL '5 days',
    NOW() - INTERVAL '5 days'
WHERE NOT EXISTS (
    SELECT 1 FROM notifications 
    WHERE title = 'Nueva solicitud de contrato' 
    AND message = 'Antonio Perez Martinez ha solicitado un contrato'
);

INSERT INTO notifications (user_id, title, message, notification_type, read_at, created_at, updated_at)
SELECT 
    (SELECT id FROM users WHERE email = 'alexander.ramos@example.com'),
    'Contrato aprobado',
    'Tu solicitud de contrato ha sido aprobada',
    'contract_approved',
    NOW() - INTERVAL '2 months',
    NOW() - INTERVAL '3 months',
    NOW() - INTERVAL '2 months'
WHERE NOT EXISTS (
    SELECT 1 FROM notifications 
    WHERE title = 'Contrato aprobado' 
    AND message = 'Tu solicitud de contrato ha sido aprobada'
);

\endif
