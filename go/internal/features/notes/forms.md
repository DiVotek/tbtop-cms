## Keep no submissions

The cms then neither stores a submission nor sends a notification of it, so without the host's own code it
is lost while the visitor reads that it was sent. Give every form block a `Handle` (`FormHandler`) that
passes the submission on.
