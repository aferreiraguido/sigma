-- SIGMA Database Schema for HLR/EIR
-- Run on PostgreSQL initialization

-- Enable UUID extension
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- ============================================================
-- HLR Subscriber Profiles
-- ============================================================
CREATE TABLE hlr_subscribers (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    imsi VARCHAR(15) UNIQUE NOT NULL,           -- IMSI (International Mobile Subscriber Identity)
    msisdn VARCHAR(15) UNIQUE NOT NULL,         -- MSISDN (Phone number)
    iccid VARCHAR(20) UNIQUE,                   -- ICCID (SIM card ID)
    
    -- Subscriber Status
    status VARCHAR(20) NOT NULL DEFAULT 'active', -- active, suspended, terminated
    service_profile VARCHAR(50) DEFAULT 'default',
    
    -- Location Information (updated by MAP operations)
    current_vlr_gt VARCHAR(20),                 -- VLR Global Title
    current_msc_gt VARCHAR(20),                 -- MSC Global Title
    location_area_id VARCHAR(10),               -- LAI
    cell_id VARCHAR(10),                        -- Cell ID
    last_location_update TIMESTAMP WITH TIME ZONE,
    
    -- Authentication
    ki VARCHAR(32),                             -- Authentication Key (Ki) - encrypted
    opc VARCHAR(32),                            -- Operator Variant (Opc) - encrypted
    amf VARCHAR(4),                             -- Authentication Management Field
    
    -- Subscription Data
    teleservice_list TEXT[],                    -- Subscribed teleservices
    bearer_service_list TEXT[],                 -- Subscribed bearer services
    ss_list TEXT[],                             -- Supplementary Services
    odb_data TEXT,                              -- Operator Determined Barring
    
    -- Roaming
    roaming_allowed BOOLEAN DEFAULT true,
    roaming_restricted BOOLEAN DEFAULT false,
    
    -- Timestamps
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    provisioned_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX idx_hlr_imsi ON hlr_subscribers(imsi);
CREATE INDEX idx_hlr_msisdn ON hlr_subscribers(msisdn);
CREATE INDEX idx_hlr_iccid ON hlr_subscribers(iccid);
CREATE INDEX idx_hlr_status ON hlr_subscribers(status);

-- ============================================================
-- EIR Equipment Identity Register
-- ============================================================
CREATE TABLE eir_equipment (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    imei VARCHAR(15) UNIQUE NOT NULL,           -- IMEI (15 digits)
    imei_sv VARCHAR(16),                        -- IMEI with Software Version
    
    -- Equipment Status (per 3GPP TS 22.016)
    status VARCHAR(20) NOT NULL DEFAULT 'white', -- white, grey, black
    
    -- Equipment Details
    tac VARCHAR(8) NOT NULL,                    -- Type Allocation Code (first 8 digits)
    manufacturer VARCHAR(100),
    model VARCHAR(100),
    device_type VARCHAR(50),                    -- phone, tablet, iot, wearable, etc.
    
    -- Blacklist/Greylist Reason
    list_reason VARCHAR(200),
    reported_by VARCHAR(100),
    reported_at TIMESTAMP WITH TIME ZONE,
    
    -- Timestamps
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

CREATE INDEX idx_eir_imei ON eir_equipment(imei);
CREATE INDEX idx_eir_tac ON eir_equipment(tac);
CREATE INDEX idx_eir_status ON eir_equipment(status);

-- ============================================================
-- CDRs (Call Detail Records) - Basic Storage
-- ============================================================
CREATE TABLE cdrs (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    record_type VARCHAR(20) NOT NULL,           -- voice, sms, ussd, mms, data
    direction VARCHAR(10) NOT NULL,             -- MO, MT
    
    -- Parties
    calling_imsi VARCHAR(15),
    calling_msisdn VARCHAR(15),
    calling_imei VARCHAR(15),
    called_imsi VARCHAR(15),
    called_msisdn VARCHAR(15),
    called_imei VARCHAR(15),
    
    -- Network Elements
    originating_msc_gt VARCHAR(20),
    terminating_msc_gt VARCHAR(20),
    originating_vlr_gt VARCHAR(20),
    terminating_vlr_gt VARCHAR(20),
    
    -- Timing
    setup_time TIMESTAMP WITH TIME ZONE,
    answer_time TIMESTAMP WITH TIME ZONE,
    release_time TIMESTAMP WITH TIME ZONE,
    duration_seconds INTEGER,
    
    -- Result
    cause_code INTEGER,
    cause_description VARCHAR(100),
    
    -- Billing
    charged_party VARCHAR(10),                  -- calling, called
    charge_amount DECIMAL(10,4),
    currency VARCHAR(3) DEFAULT 'USD',
    
    -- Raw Data (for debugging)
    raw_map_data JSONB,
    
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

CREATE INDEX idx_cdr_calling_imsi ON cdrs(calling_imsi);
CREATE INDEX idx_cdr_called_imsi ON cdrs(called_imsi);
CREATE INDEX idx_cdr_setup_time ON cdrs(setup_time);
CREATE INDEX idx_cdr_record_type ON cdrs(record_type);

-- ============================================================
-- USSD Sessions (also stored in Redis, but persistent backup)
-- ============================================================
CREATE TABLE ussd_sessions (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    session_id VARCHAR(64) UNIQUE NOT NULL,     -- Dialog ID / Transaction ID
    imsi VARCHAR(15) NOT NULL,
    msisdn VARCHAR(15) NOT NULL,
    imei VARCHAR(15),
    
    -- USSD Data
    ussd_string VARCHAR(160),
    dcs SMALLINT,                               -- Data Coding Scheme
    current_menu VARCHAR(100),
    step_count INTEGER DEFAULT 0,
    
    -- State
    state VARCHAR(20) NOT NULL DEFAULT 'active', -- active, waiting, terminated, timed_out
    ttl_seconds INTEGER DEFAULT 180,
    
    -- Backend Interaction
    webhook_url VARCHAR(500),
    last_webhook_response TEXT,
    webhook_retries INTEGER DEFAULT 0,
    
    -- TCAP Dialog
    local_tid BIGINT,
    remote_tid BIGINT,
    opc VARCHAR(20),
    dpc VARCHAR(20),
    
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    expires_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX idx_ussd_session_id ON ussd_sessions(session_id);
CREATE INDEX idx_ussd_imsi ON ussd_sessions(imsi);
CREATE INDEX idx_ussd_state ON ussd_sessions(state);
CREATE INDEX idx_ussd_expires ON ussd_sessions(expires_at);

-- ============================================================
-- Function to update updated_at timestamp
-- ============================================================
CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ language 'plpgsql';

-- Triggers for updated_at
CREATE TRIGGER update_hlr_subscribers_updated_at BEFORE UPDATE ON hlr_subscribers FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER update_eir_equipment_updated_at BEFORE UPDATE ON eir_equipment FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER update_ussd_sessions_updated_at BEFORE UPDATE ON ussd_sessions FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- ============================================================
-- Sample Data for Testing
-- ============================================================
-- Test subscriber
INSERT INTO hlr_subscribers (imsi, msisdn, iccid, status, service_profile, ki, opc, amf)
VALUES 
('123456789012345', '15551234567', '8901234567890123456', 'active', 'default', 
 '000102030405060708090A0B0C0D0E0F', '000102030405060708090A0B0C0D0E0F', '8000')
ON CONFLICT (imsi) DO NOTHING;

-- Test equipment (white list)
INSERT INTO eir_equipment (imei, tac, manufacturer, model, device_type, status)
VALUES 
('351234567890123', '35123456', 'TestCorp', 'SigmaPhone 1', 'phone', 'white'),
('359876543210987', '35987654', 'IoTDevices', 'SensorNode v2', 'iot', 'white')
ON CONFLICT (imei) DO NOTHING;

-- Test equipment (black list - stolen)
INSERT INTO eir_equipment (imei, tac, manufacturer, model, device_type, status, list_reason, reported_by)
VALUES 
('350000000000001', '35000000', 'Stolen', 'Unknown', 'phone', 'black', 'Reported stolen', 'Police')
ON CONFLICT (imei) DO NOTHING;