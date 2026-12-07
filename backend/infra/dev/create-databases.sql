-- Local dev only. Runs once, on an empty postgres volume, so the services
-- behind the Savings stack each get their own database.
CREATE DATABASE ledger;
CREATE DATABASE compliance;
CREATE DATABASE partner_adapters;
CREATE DATABASE savings;
CREATE DATABASE wallet;
CREATE DATABASE quotes_fx;
CREATE DATABASE recipients;
CREATE DATABASE reconciliation;
CREATE DATABASE audit;
CREATE DATABASE chat;
CREATE DATABASE growth;
CREATE DATABASE billpay;
CREATE DATABASE scheduler;
CREATE DATABASE notifications;
CREATE DATABASE back_office;
