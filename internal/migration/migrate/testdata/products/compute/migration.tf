terraform {
  required_providers {
    fastly = {
      source  = "fastly/fastly"
      version = ">= 20.0.0"
    }
  }
}

resource "fastly_service_product_api_discovery" "demo" {
  service_id = fastly_service_compute_auto.demo.id
  enabled    = true
}

import {
  to = fastly_service_product_api_discovery.demo
  id = fastly_service_compute_auto.demo.id
}

resource "fastly_service_product_domain_inspector" "demo" {
  service_id = fastly_service_compute_auto.demo.id
  enabled    = true
}

import {
  to = fastly_service_product_domain_inspector.demo
  id = fastly_service_compute_auto.demo.id
}

resource "fastly_service_product_fanout" "demo" {
  service_id = fastly_service_compute_auto.demo.id
  enabled    = true
}

import {
  to = fastly_service_product_fanout.demo
  id = fastly_service_compute_auto.demo.id
}

resource "fastly_service_product_log_explorer_insights" "demo" {
  service_id = fastly_service_compute_auto.demo.id
  enabled    = true
}

import {
  to = fastly_service_product_log_explorer_insights.demo
  id = fastly_service_compute_auto.demo.id
}

resource "fastly_service_product_websockets" "demo" {
  service_id = fastly_service_compute_auto.demo.id
  enabled    = false
}

import {
  to = fastly_service_product_websockets.demo
  id = fastly_service_compute_auto.demo.id
}

resource "fastly_service_product_bot_management" "demo" {
  service_id   = fastly_service_compute_auto.demo.id
  enabled      = true
  contentguard = "off"
}

import {
  to = fastly_service_product_bot_management.demo
  id = fastly_service_compute_auto.demo.id
}

resource "fastly_service_product_ddos_protection" "demo" {
  service_id = fastly_service_compute_auto.demo.id
  enabled    = true
  mode       = "block"
}

import {
  to = fastly_service_product_ddos_protection.demo
  id = fastly_service_compute_auto.demo.id
}

resource "fastly_service_product_ngwaf" "demo" {
  service_id   = fastly_service_compute_auto.demo.id
  enabled      = true
  workspace_id = "ws-123"
}

import {
  to = fastly_service_product_ngwaf.demo
  id = fastly_service_compute_auto.demo.id
}

moved {
  from = fastly_service_compute.demo
  to   = fastly_service_compute_auto.demo
}
