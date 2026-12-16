{% if helpers.exists('OPNsense.SpngAgent.general.enabled') and OPNsense.SpngAgent.general.enabled == '1' %}
@@SERVICE_NAME@@_enable="YES"
{% else %}
@@SERVICE_NAME@@_enable="NO"
{% endif %}
@@SERVICE_NAME@@_config="@@PATH_CONFIG@@"
