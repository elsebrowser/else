#include "Workers.h"
#include <sys/socket.h>
#include <string.h>

// Transfer only the newly created pipes. The launcher never receives rights.
int send_worker(int socket, int input, int output, int lease, int diagnostics) {
    int fds[] = { input, output, lease, diagnostics };
    size_t size = (diagnostics < 0 ? 3 : 4) * sizeof(int);
    union {
        struct cmsghdr alignment;
        char bytes[CMSG_SPACE(sizeof(fds))];
    } control = {0};
    char ok = 1;
    struct iovec payload = { &ok, 1 };
    struct msghdr msg = {0};
    msg.msg_iov = &payload;
    msg.msg_iovlen = 1;
    msg.msg_control = control.bytes;
    msg.msg_controllen = CMSG_SPACE(size);
    struct cmsghdr *c = CMSG_FIRSTHDR(&msg);
    c->cmsg_level = SOL_SOCKET;
    c->cmsg_type = SCM_RIGHTS;
    c->cmsg_len = CMSG_LEN(size);
    memcpy(CMSG_DATA(c), fds, size);
    return sendmsg(socket, &msg, 0) == 1;
}
