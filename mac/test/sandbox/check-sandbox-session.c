// Test launcher only. App Sandbox can abort before main when a restricted
// runner denies the bootstrap lookup. Never turn that into a passing test.
#include <mach/mach.h>
#include <servers/bootstrap.h>
#include <stdio.h>

int main(void) {
    mach_port_t service = MACH_PORT_NULL;
    kern_return_t result = bootstrap_look_up(bootstrap_port, "com.apple.secinitd", &service);
    if (result == BOOTSTRAP_NOT_PRIVILEGED) {
        fprintf(stderr, "This session denies access to com.apple.secinitd.\n"
                        "Run this test in Terminal on the logged-in Mac.\n");
        return 1;
    }
    if (result == BOOTSTRAP_SUCCESS) mach_port_deallocate(mach_task_self(), service);
    return 0;
}
