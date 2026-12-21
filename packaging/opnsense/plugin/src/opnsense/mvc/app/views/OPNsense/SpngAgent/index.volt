{#
 # Smokeping-ng satellite: page Services > Smokeping-ng Satellite.
 # Top: state of the satellite (refreshes itself). Middle: settings and connection test. Bottom: log.
 # SPDX-License-Identifier: AGPL-3.0-only
 #}

<style>
    #spngagent-state td.spngagent-name { width: 28%; font-weight: 600; }
    #spngagent-log { max-height: 22em; overflow: auto; white-space: pre-wrap; word-break: break-word; font-size: 12px; }
    #spngagent-check-result td.spngagent-name { width: 18%; font-weight: 600; }
    #spngagent-notes .alert { margin-bottom: 10px; }
</style>

<script>
$(document).ready(function() {
    const refreshSeconds = @@STATUS_REFRESH_SECONDS@@;
    const requestTimeoutMs = @@REQUEST_TIMEOUT_SECONDS@@ * 1000;
    // The connection test runs up to its own limit; the answer may need one ordinary wait on top.
    const checkTimeoutMs = (@@CHECK_TIMEOUT_SECONDS@@ + @@REQUEST_TIMEOUT_SECONDS@@) * 1000;
    const logDelayMs = @@LOG_DELAY_AFTER_APPLY_SECONDS@@ * 1000;

    // Turns a failed request into a sentence with the reason and the next step; the status code follows in brackets.
    function explain(xhr, textStatus, what) {
        const code = xhr && xhr.status ? ' (HTTP ' + xhr.status + ')' : '';
        const body = xhr && xhr.responseJSON;
        if (body && (body.message || body.errorMessage)) {
            return what + ': ' + (body.message || body.errorMessage) + code;
        }
        if (textStatus === 'timeout') {
            return what + ': the firewall did not answer in time. Wait a moment and try again.';
        }
        if (!xhr || xhr.status === 0) {
            return what + ': the firewall cannot be reached from this browser. Check the network and reload the page.';
        }
        if (xhr.status === 401 || xhr.status === 403) {
            return what + ': your session has ended or lacks the right for this page. Log in again' +
                ' or ask an administrator for the privilege "Services: Smokeping-ng Satellite".' + code;
        }
        if (xhr.status >= 500) {
            return what + ': the firewall had an internal problem. Look at System > Log Files > Web GUI and try again.' + code;
        }
        if (textStatus === 'parsererror') {
            return what + ': the answer was no data but a web page, often after a logout. Reload the page.' + code;
        }
        return what + ': the request failed. Reload the page and try again.' + code;
    }

    function request(type, url, data, timeout) {
        return $.ajax({
            url: url, type: type, dataType: 'json', timeout: timeout || requestTimeoutMs,
            contentType: data ? 'application/json' : undefined,
            data: data ? JSON.stringify(data) : undefined
        });
    }

    function badge(kind, text) {
        return $('<span class="label"></span>').addClass('label-' + kind).text(text);
    }

    function row(name, content) {
        const td = $('<td></td>');
        if (typeof content === 'string') { td.text(content); } else { td.append(content); }
        return $('<tr></tr>').append($('<td class="spngagent-name"></td>').text(name)).append(td);
    }

    function ago(iso) {
        if (!iso) { return 'never'; }
        const seconds = Math.max(0, Math.round((Date.now() - Date.parse(iso)) / 1000));
        if (seconds < 90) { return seconds + ' s ago'; }
        if (seconds < 5400) { return Math.round(seconds / 60) + ' min ago'; }
        return Math.round(seconds / 3600) + ' h ago';
    }

    function showInfo(info) {
        const notes = $('#spngagent-notes').empty();
        const table = $('#spngagent-state tbody').empty();
        if (info.status === 'error') {
            notes.append($('<div class="alert alert-danger"></div>').text(info.message));
            return;
        }
        const s = info.status;
        let kind = 'info';
        if (!info.running) { kind = 'warning'; }
        else if (info.stale || (s && !s.connected)) { kind = 'danger'; }
        else if (s && s.connected) { kind = 'success'; }
        notes.append($('<div class="alert"></div>').addClass('alert-' + kind).text(info.message));

        table.append(row('Service', info.running ? badge('success', 'running') : badge('default', 'not running')));
        if (!s) { return; }
        table.append(row('Server', s.connected ? badge('success', 'connected') : badge('danger', 'not connected')));
        if (s.problem) { table.append(row('Latest problem', s.problem)); }
        table.append(row('Checks', String(s.checks)));
        table.append(row('Last contact', ago(s.lastContact)));
        table.append(row('Last delivery', ago(s.lastDelivery)));
        table.append(row('Waiting rounds', String(s.buffered)));
        table.append(row('Satellite version', s.version || 'unknown'));
        table.append(row('Status written', ago(s.updatedAt) + (info.stale ? ' (too old)' : '')));
    }

    function loadInfo() {
        request('GET', '/api/spngagent/service/info')
            .done(showInfo)
            .fail(function(xhr, textStatus) { showInfo({status: 'error', message: explain(xhr, textStatus, 'The state could not be loaded')}); });
    }

    function loadLog() {
        const field = $('#spngagent-log');
        request('GET', '/api/spngagent/service/log')
            .done(function(data) {
                if (data.status === 'error') { field.text(data.message); return; }
                field.text(data.lines && data.lines.length ? data.lines.join('\n') : (data.message || 'The log is empty.'));
                field.scrollTop(field[0].scrollHeight);
            })
            .fail(function(xhr, textStatus) { field.text(explain(xhr, textStatus, 'The log could not be loaded')); });
    }

    function showCheck(report) {
        const table = $('#spngagent-check-result tbody').empty();
        const box = $('#spngagent-check-summary').empty();
        box.append($('<div class="alert"></div>').addClass(report.ok ? 'alert-success' : 'alert-danger')
            .text(report.ok ? 'Everything works: the satellite can measure for the server.' : 'Something does not work yet; see the lines below.'));
        (report.checks || []).forEach(function(c) {
            const state = c.skipped ? badge('default', 'skipped') : (c.ok ? badge('success', 'OK') : badge('danger', 'failed'));
            const text = $('<span></span>').text(c.message + (!c.ok && c.hint ? ' Next: ' + c.hint : ''));
            table.append(row(c.name, $('<span></span>').append(state).append(' ').append(text)));
        });
    }

    function formValues() {
        return {spngagent: {general: {
            server: $('#spngagent\\.general\\.server').val(),
            token: $('#spngagent\\.general\\.token').val(),
            allow: ($('#spngagent\\.general\\.allow').val() || []).join(',')
        }}};
    }

    mapDataToFormUI({'frm_spngagent': '/api/spngagent/settings/get'}).done(function(data) {
        const saved = data && data.frm_spngagent && data.frm_spngagent.tokenSaved;
        $('#spngagent\\.general\\.token').attr('placeholder', saved ? 'saved - leave empty to keep it' : 'spng_...');
        formatTokenizersUI();
        $('.selectpicker').selectpicker('refresh');
    });
    updateServiceControlUI('spngagent');
    loadInfo();
    loadLog();
    setInterval(function() { loadInfo(); updateServiceControlUI('spngagent'); }, refreshSeconds * 1000);

    $('#spngagent-log-refresh').click(loadLog);
    $('#spngagent-check').click(function() {
        const button = $(this).prop('disabled', true);
        $('#spngagent-check-summary').empty().append($('<div class="alert alert-info"></div>').text('Testing the connection...'));
        $('#spngagent-check-result tbody').empty();
        request('POST', '/api/spngagent/service/check', formValues(), checkTimeoutMs)
            .done(showCheck)
            .fail(function(xhr, textStatus) {
                $('#spngagent-check-summary').empty().append($('<div class="alert alert-danger"></div>')
                    .text(explain(xhr, textStatus, 'The connection test could not run')));
            })
            .always(function() { button.prop('disabled', false); });
    });

    $('#reconfigureAct').SimpleActionButton({
        onPreAction: function() {
            const done = $.Deferred();
            saveFormToEndpoint('/api/spngagent/settings/set', 'frm_spngagent', done.resolve, true, done.reject);
            return done;
        },
        onAction: function() {
            $('#spngagent\\.general\\.token').val('');
            updateServiceControlUI('spngagent');
            loadInfo();
            setTimeout(loadLog, logDelayMs);
        }
    });
});
</script>

<div class="content-box">
    <div class="content-box-main" style="padding: 15px;">
        <div id="spngagent-notes"></div>
        <table class="table table-condensed" id="spngagent-state"><tbody></tbody></table>
    </div>
</div>

<div class="content-box">
    {{ partial('layout_partials/base_form', ['fields': settings, 'id': 'frm_spngagent']) }}
    <div class="content-box-main" style="padding: 0 15px 15px 15px;">
        <button class="btn btn-default" id="spngagent-check" type="button">
            <i class="fa fa-plug fa-fw"></i> Test connection
        </button>
        <span class="text-muted" style="margin-left: 10px;">Tests the values above without saving them.</span>
        <div id="spngagent-check-summary" style="margin-top: 10px;"></div>
        <table class="table table-condensed" id="spngagent-check-result"><tbody></tbody></table>
    </div>
</div>

{{ partial('layout_partials/base_apply_button', {'data_endpoint': '/api/spngagent/service/reconfigure', 'data_service_widget': 'spngagent'}) }}

<div class="content-box" style="margin-top: 15px;">
    <div class="content-box-main" style="padding: 15px;">
        <h3>Log of the satellite</h3>
        <button class="btn btn-default" id="spngagent-log-refresh" type="button">
            <i class="fa fa-refresh fa-fw"></i> Refresh log
        </button>
        <pre id="spngagent-log" style="margin-top: 10px;">Loading the latest lines...</pre>
    </div>
</div>
